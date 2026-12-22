package manager

import (
	"debug/buildinfo"
	"debug/elf"
	"debug/macho"
	"debug/pe"
	"errors"
	"strings"
)

// verifyIdentity never executes a downloaded executable. Require the actual
// OS/CPU header and official Go main module identity, not just its filename.
func verifyIdentity(name, kind, goos, arch string) error {
	match := false
	switch goos {
	case "windows":
		f, err := pe.Open(name)
		if err != nil {
			return errors.New("core is not a valid Windows executable")
		}
		match = (arch == "amd64" && f.Machine == pe.IMAGE_FILE_MACHINE_AMD64) ||
			(arch == "arm64" && f.Machine == pe.IMAGE_FILE_MACHINE_ARM64)
		match = match && f.Characteristics&pe.IMAGE_FILE_EXECUTABLE_IMAGE != 0 && f.Characteristics&pe.IMAGE_FILE_DLL == 0
		f.Close()
	case "linux":
		f, err := elf.Open(name)
		if err != nil {
			return errors.New("core is not a valid Linux executable")
		}
		match = (arch == "amd64" && f.Machine == elf.EM_X86_64) ||
			(arch == "arm64" && f.Machine == elf.EM_AARCH64)
		match = match && f.Class == elf.ELFCLASS64 && (f.Type == elf.ET_EXEC || f.Type == elf.ET_DYN)
		f.Close()
	case "darwin":
		f, err := macho.Open(name)
		if err != nil {
			return errors.New("core is not a valid macOS executable")
		}
		match = (arch == "amd64" && f.Cpu == macho.CpuAmd64) ||
			(arch == "arm64" && f.Cpu == macho.CpuArm64)
		match = match && f.Type == macho.TypeExec
		f.Close()
	}
	if !match {
		return errors.New("core executable platform/CPU mismatch")
	}
	info, err := buildinfo.ReadFile(name)
	if err != nil {
		return errors.New("missing official Go executable build identity")
	}
	module := strings.ToLower(info.Main.Path)
	mainPackage := strings.ToLower(info.Path)
	want := map[string]string{
		SingBox: "github.com/sagernet/sing-box",
		Mihomo:  "github.com/metacubex/mihomo",
		Xray:    "github.com/xtls/xray-core",
	}[kind]
	if want == "" || module != want || (mainPackage != want && !strings.HasPrefix(mainPackage, want+"/")) {
		return errors.New("core executable build identity does not match official project")
	}
	return nil
}
