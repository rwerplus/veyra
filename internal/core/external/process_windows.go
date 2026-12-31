//go:build windows

package external

import (
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Join once, before CreateProcess, so even a crash during Start cannot leave
// an unassigned child. Only the isolated daemon starts these cores. Its one
// non-inheritable job handle must live until Windows tears down the daemon.
var daemonJob struct {
	sync.Mutex
	handle  windows.Handle
	limited windows.Token
}

func tokenValue(t windows.Token, class uint32) (uint32, error) {
	var value, size uint32
	err := windows.GetTokenInformation(t, class, (*byte)(unsafe.Pointer(&value)), 4, &size)
	if err == nil && size != 4 {
		return 0, errors.New("令牌信息长度无效")
	}
	return value, err
}

func checkLimitedToken(current, candidate windows.Token) error {
	user, err := current.GetTokenUser()
	if err != nil {
		return err
	}
	owner, err := candidate.GetTokenUser()
	if err != nil {
		return err
	}
	if !owner.User.Sid.Equals(user.User.Sid) {
		return errors.New("进程与后台账户不一致")
	}
	session, err := tokenValue(current, windows.TokenSessionId)
	if err != nil {
		return err
	}
	for _, check := range []struct{ class, want uint32 }{
		{windows.TokenType, windows.TokenPrimary},
		{windows.TokenSessionId, session},
		{windows.TokenElevation, 0},
		{windows.TokenUIAccess, 0},
	} {
		got, err := tokenValue(candidate, check.class)
		if err != nil {
			return err
		}
		if got != check.want {
			return fmt.Errorf("没有可用的普通权限主令牌 (%d)", check.class)
		}
	}
	admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if err != nil {
		return err
	}
	groups, err := candidate.GetTokenGroups()
	if err != nil {
		return err
	}
	for _, group := range groups.AllGroups() {
		if group.Sid.Equals(admins) && group.Attributes&windows.SE_GROUP_USE_FOR_DENY_ONLY == 0 {
			return errors.New("外部内核不能拥有管理员权限")
		}
	}
	return nil
}

// A linked UAC token may be identification-only (ERROR_BAD_IMPERSONATION_LEVEL).
// Create a restricted primary token from this process instead. That also keeps
// ordinary os/exec pipe handling, cancellation and job inheritance intact.
func standardToken() (windows.Token, error) {
	const (
		disableMaxPrivilege = 0x1
		luaToken            = 0x4
	)
	create := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken")
	var current windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_ADJUST_DEFAULT|windows.TOKEN_ASSIGN_PRIMARY, &current); err != nil {
		return 0, err
	}
	defer current.Close()
	var limited windows.Token
	if ok, _, e := create.Call(uintptr(current), disableMaxPrivilege|luaToken, 0, 0, 0, 0, 0, 0, uintptr(unsafe.Pointer(&limited))); ok == 0 {
		return 0, fmt.Errorf("创建受限令牌：%w", e)
	}
	if limited == 0 {
		return 0, errors.New("未能创建受限令牌")
	}
	if err := setLimitedDefaults(limited); err != nil {
		limited.Close()
		return 0, err
	}
	if err := restrictIntegrity(limited); err != nil {
		limited.Close()
		return 0, fmt.Errorf("设置完整性级别：%w", err)
	}
	if err := checkLimitedToken(current, limited); err != nil {
		limited.Close()
		return 0, err
	}
	return limited, nil
}

// A default DACL inherited from an administrator may exclude the restricted
// user from its own objects. Change only the new token, never the desktop.
func setLimitedDefaults(t windows.Token) error {
	user, err := t.GetTokenUser()
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;SY)(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetTokenInformation(t, windows.TokenDefaultDacl, (*byte)(unsafe.Pointer(&dacl)), uint32(unsafe.Sizeof(dacl)))
}

func restrictIntegrity(t windows.Token) error {
	sid, err := windows.CreateWellKnownSid(windows.WinMediumLabelSid)
	if err != nil {
		return err
	}
	label := windows.Tokenmandatorylabel{Label: windows.SIDAndAttributes{Sid: sid, Attributes: windows.SE_GROUP_INTEGRITY}}
	return windows.SetTokenInformation(t, windows.TokenIntegrityLevel, (*byte)(unsafe.Pointer(&label)), label.Size())
}

func configureCommand(c *exec.Cmd) error {
	c.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	daemonJob.Lock()
	defer daemonJob.Unlock()
	elevated, err := tokenValue(windows.GetCurrentProcessToken(), windows.TokenElevation)
	if err != nil {
		return startFailure("无法确认后台权限", err)
	}
	if elevated != 0 {
		if daemonJob.limited == 0 {
			token, err := standardToken()
			if err != nil {
				return startFailure("无法以普通权限启动外部内核，请退出后以普通用户打开 Velora", err)
			}
			daemonJob.limited = token
		}
		c.SysProcAttr.Token = syscall.Token(daemonJob.limited)
	}
	if daemonJob.handle != 0 {
		return nil
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return startFailure("无法创建外部内核进程组", err)
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits)))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, windows.CurrentProcess())
	}
	if err != nil {
		_ = windows.CloseHandle(job)
		return startFailure("无法管理外部内核进程生命周期", err)
	}
	daemonJob.handle = job
	return nil
}
