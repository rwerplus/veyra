//go:build windows

package api

import (
	"fmt"
	"os"
	"runtime"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

func currentUserSID() (string, error) {
	token := windows.GetCurrentProcessToken()
	u, err := token.GetTokenUser()
	if err != nil {
		return "", err
	}
	return u.User.Sid.String(), nil
}

// Windows elevated tokens may default the owner of newly created filesystem
// objects to BUILTIN\Administrators. That is deliberately not accepted by
// checkOwner: a group owner could change a credential's DACL. Normalize only
// this process's default creation owner, before any directory, token, database
// or SQLite sidecar is created. Existing filesystem objects are never reowned.
var (
	privateCreationOnce sync.Once
	privateCreationErr  error
)

// tokenOwnerInfo is the native TOKEN_OWNER structure.
type tokenOwnerInfo struct {
	Owner *windows.SID
}

func setPrivateCreationOwner() error {
	queryToken := windows.GetCurrentProcessToken()
	user, err := queryToken.GetTokenUser()
	if err != nil {
		return err
	}
	// Avoid requesting TOKEN_ADJUST_DEFAULT when a standard user's token
	// already specifies the desired owner.
	var size uint32
	if err := windows.GetTokenInformation(queryToken, windows.TokenOwner, nil, 0, &size); err != windows.ERROR_INSUFFICIENT_BUFFER {
		return fmt.Errorf("query default token owner size: %w", err)
	}
	if size < uint32(unsafe.Sizeof(tokenOwnerInfo{})) {
		return fmt.Errorf("invalid default token owner size: %d", size)
	}
	info := make([]byte, size)
	if err := windows.GetTokenInformation(queryToken, windows.TokenOwner, &info[0], size, &size); err != nil {
		return fmt.Errorf("query default token owner: %w", err)
	}
	current := (*tokenOwnerInfo)(unsafe.Pointer(&info[0]))
	if current.Owner != nil && current.Owner.String() == user.User.Sid.String() {
		runtime.KeepAlive(info)
		return nil
	}

	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_ADJUST_DEFAULT, &token); err != nil {
		return fmt.Errorf("open process token for creation owner: %w", err)
	}
	defer token.Close()
	owner := tokenOwnerInfo{Owner: user.User.Sid}
	err = windows.SetTokenInformation(token, windows.TokenOwner, (*byte)(unsafe.Pointer(&owner)), uint32(unsafe.Sizeof(owner)))
	runtime.KeepAlive(user)
	if err != nil {
		return fmt.Errorf("set current-user creation owner: %w", err)
	}
	return nil
}

func privateSDDL(inherit bool) (string, error) {
	sid, err := currentUserSID()
	if err != nil {
		return "", err
	}
	flags := ""
	if inherit {
		flags = "OICI"
	}
	return fmt.Sprintf("D:P(A;%s;GA;;;SY)(A;%s;GA;;;%s)", flags, flags, sid), nil
}
func checkOwner(path string) error {
	sid, err := currentUserSID()
	if err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return err
	}
	if owner == nil || owner.String() != sid {
		return fmt.Errorf("private path is not owned by the current user: %s", path)
	}
	return nil
}

// Verify the actual ACL rather than assuming a successful setter or mode
// bits protect a Windows credential file.
func verifyPrivateACL(path string) error {
	sid, err := currentUserSID()
	if err != nil {
		return err
	}
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	if sd == nil {
		return fmt.Errorf("missing private ACL")
	}
	ctrl, _, err := sd.Control()
	if err != nil {
		return err
	}
	if ctrl&windows.SE_DACL_PROTECTED == 0 {
		return fmt.Errorf("credential ACL inheritance is not protected")
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	if acl == nil || acl.AceCount == 0 {
		return fmt.Errorf("credential file has no restrictive ACL")
	}
	hasUser, hasSystem := false, false
	for i := uint32(0); i < uint32(acl.AceCount); i++ {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(acl, i, &ace); err != nil {
			return err
		}
		if ace == nil || ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE {
			return fmt.Errorf("unexpected credential ACL entry")
		}
		who := (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String()
		if who == sid {
			hasUser = true
		} else if who != "S-1-5-18" {
			return fmt.Errorf("credential ACL allows another principal")
		}
		if who == "S-1-5-18" {
			hasSystem = true
		}
	}
	if !hasUser || !hasSystem {
		return fmt.Errorf("credential ACL is missing current user or SYSTEM")
	}
	return nil
}
func restrictACL(path string, inherit bool) error {
	if err := checkOwner(path); err != nil {
		return err
	}
	sddl, err := privateSDDL(inherit)
	if err != nil {
		return err
	}
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return err
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	// Protect against permissive ACL inheritance from a custom data directory.
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT,
		windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION,
		nil, nil, dacl, nil); err != nil {
		return err
	}
	return verifyPrivateACL(path)
}
func PreparePrivateDir(path string) error {
	privateCreationOnce.Do(func() { privateCreationErr = setPrivateCreationOwner() })
	if privateCreationErr != nil {
		return privateCreationErr
	}
	if err := os.MkdirAll(path, 0700); err != nil {
		return err
	}
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsafe credential directory: %s", path)
	}
	return restrictACL(path, true)
}
func checkRegularOwner(path string) error {
	st, err := os.Lstat(path)
	if err != nil {
		return err
	}
	if !st.Mode().IsRegular() || st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("unsafe credential file: %s", path)
	}
	return checkOwner(path)
}
func checkPrivateRegular(path string) error {
	if err := checkRegularOwner(path); err != nil {
		return err
	}
	return verifyPrivateACL(path)
}
func SecurePrivateFile(path string) error {
	if err := checkRegularOwner(path); os.IsNotExist(err) {
		return nil
	} else if err != nil {
		return err
	}
	return restrictACL(path, false)
}
