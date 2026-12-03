//go:build windows

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func protectSecret(clear []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(clear))}
	if len(clear) > 0 {
		in.Data = &clear[0]
	}
	var out windows.DataBlob
	if err := windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}
func unprotectSecret(secret []byte) ([]byte, error) {
	in := windows.DataBlob{Size: uint32(len(secret))}
	if len(secret) > 0 {
		in.Data = &secret[0]
	}
	var out windows.DataBlob
	if err := windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out); err != nil {
		return nil, err
	}
	defer windows.LocalFree(windows.Handle(uintptr(unsafe.Pointer(out.Data))))
	return append([]byte(nil), unsafe.Slice(out.Data, int(out.Size))...), nil
}
func securePath(file string, dir bool) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return err
	}
	inherit := ""
	if dir {
		inherit = "OICI"
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;" + inherit + ";FA;;;SY)(A;" + inherit + ";FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}
func prepareChild(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
}
func ownChild(pid int) (func(), error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	handle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	defer windows.CloseHandle(handle)
	if err = windows.AssignProcessToJobObject(job, handle); err != nil {
		windows.CloseHandle(job)
		return nil, err
	}
	return func() { windows.CloseHandle(job) }, nil
}

const referenceGoHash = "B2CD4A39E987E8285EFA08AE3EBF990A26FCD42B16C49EE5CC3F3B9CC372B36F"
const engineName = "go2rtc.exe"
const defaultMainSource = "dvrip"

func readPrivateFile(path string, max int64) ([]byte, error) { return os.ReadFile(path) }
func publishVault(temp, dest string) error                   { return os.Rename(temp, dest) }
func publishTLS(temp, dest string, exists bool) error        { return os.Rename(temp, dest) }
func tlsVaultPath(dir string) string                         { return filepath.Join(dir, "tls.dpapi") }
func tlsDirectory(dir string) string                         { return filepath.Join(filepath.Dir(dir), "0.5") }
func terminationSignals() []os.Signal                        { return []os.Signal{os.Interrupt} }
func stopChild(p *os.Process)                                { _ = p.Kill() }
func startOwnedProcess(cmd *exec.Cmd) (func(), error) {
	prepareChild(cmd)
	if e := cmd.Start(); e != nil {
		return nil, e
	}
	release, e := ownChild(cmd.Process.Pid)
	if e != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	return release, e
}

func defaultDataDir() (string, error) {
	dir, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		dir = os.Getenv("LOCALAPPDATA")
	}
	if err != nil || dir == "" {
		return "", errors.New("diretorio privado do usuario indisponivel")
	}
	// Reuse the existing encrypted vault read-only; never migrate plaintext.
	legacy := filepath.Join(dir, "Go2rtcViewer", "0.2")
	if info, e := os.Stat(vaultPath(legacy)); e == nil && info.Mode().IsRegular() {
		return legacy, nil
	}
	legacy3 := filepath.Join(dir, "Go2rtcViewer", "0.3")
	if info, e := os.Stat(vaultPath(legacy3)); e == nil && info.Mode().IsRegular() {
		return legacy3, nil
	}
	legacy4 := filepath.Join(dir, "Go2rtcViewer", "0.4")
	if info, e := os.Stat(vaultPath(legacy4)); e == nil && info.Mode().IsRegular() {
		return legacy4, nil
	}
	legacy5 := filepath.Join(dir, "Go2rtcViewer", "0.5")
	if info, e := os.Stat(vaultPath(legacy5)); e == nil && info.Mode().IsRegular() {
		return legacy5, nil
	}
	return filepath.Join(dir, "Go2rtcViewer", "0.6"), nil
}
func vaultPath(dir string) string { return filepath.Join(dir, "vault.dpapi") }
