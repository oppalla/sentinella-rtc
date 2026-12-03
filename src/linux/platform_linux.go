//go:build linux

package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

const referenceGoHash = "CD667279CE5B398641931A1BB0E65A91F455295BAE2CA35F83DC6398211E4912"
const engineName = "go2rtc-viewer-armv7"
const defaultMainSource = "nvr-rtsp"

func defaultDataDir() (string, error) { return "/var/lib/sentinella-rtc", nil }
func vaultPath(dir string) string     { return filepath.Join(dir, "vault.enc") }
func tlsVaultPath(dir string) string  { return filepath.Join(dir, "tls.enc") }
func tlsDirectory(dir string) string  { return dir }

// Reject symlinks in every component; private state dirs are owned by the service.
func noSymlinkParents(path string) error {
	abs, e := filepath.Abs(path)
	if e != nil {
		return errVault
	}
	for cur := abs; ; cur = filepath.Dir(cur) {
		i, e := os.Lstat(cur)
		if e != nil {
			return errVault
		}
		if i.Mode()&os.ModeSymlink != 0 {
			return errVault
		}
		if cur == filepath.Dir(cur) {
			break
		}
	}
	return nil
}
func securePath(path string, dir bool) error {
	if noSymlinkParents(path) != nil {
		return errVault
	}
	i, e := os.Lstat(path)
	if e != nil {
		return errVault
	}
	st, ok := i.Sys().(*syscall.Stat_t)
	if !ok || (st.Uid != uint32(os.Geteuid()) && st.Uid != 0) {
		return errVault
	}
	if i.Mode().Perm()&0077 != 0 {
		return errVault
	}
	if dir {
		if !i.IsDir() || i.Mode().Perm()&0700 != 0700 {
			return errVault
		}
	} else if !i.Mode().IsRegular() || i.Mode().Perm()&0400 == 0 {
		return errVault
	}
	return nil
}
func readPrivateFile(path string, max int64) ([]byte, error) {
	if securePath(path, false) != nil {
		return nil, errVault
	}
	fd, e := unix.Open(path, unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if e != nil {
		return nil, errVault
	}
	f := os.NewFile(uintptr(fd), "private")
	defer f.Close()
	i, e := f.Stat()
	if e != nil || !i.Mode().IsRegular() || i.Mode().Perm()&0077 != 0 || i.Size() > max {
		return nil, errVault
	}
	st, ok := i.Sys().(*syscall.Stat_t)
	if !ok || (st.Uid != uint32(os.Geteuid()) && st.Uid != 0) {
		return nil, errVault
	}
	b := make([]byte, i.Size())
	n, e := f.ReadAt(b, 0)
	if e != nil || n != len(b) {
		return nil, errVault
	}
	return b, nil
}
func credentialKey() ([]byte, error) {
	dir := os.Getenv("CREDENTIALS_DIRECTORY")
	if !filepath.IsAbs(dir) || dir == "" {
		return nil, errors.New("credencial systemd sentinella.key indisponivel")
	}
	key, e := readPrivateFile(filepath.Join(dir, "sentinella.key"), 32)
	if e != nil || len(key) != 32 {
		return nil, errors.New("credencial systemd sentinella.key invalida")
	}
	return key, nil
}
func protectSecret(clear []byte) ([]byte, error) {
	key, e := credentialKey()
	if e != nil {
		return nil, e
	}
	defer wipe(key)
	return sealEnvelope(clear, key)
}
func unprotectSecret(data []byte) ([]byte, error) {
	key, e := credentialKey()
	if e != nil {
		return nil, e
	}
	defer wipe(key)
	return openEnvelope(data, key)
}
func wipe(b []byte) {
	for i := range b {
		b[i] = 0
	}
}
func syncDirectory(dir string) error {
	f, e := os.Open(dir)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func publishVault(temp, dest string) error {
	if e := unix.Renameat2(unix.AT_FDCWD, temp, unix.AT_FDCWD, dest, unix.RENAME_NOREPLACE); e != nil {
		return e
	}
	return syncDirectory(filepath.Dir(dest))
}
func publishTLS(temp, dest string, exists bool) error {
	if !exists {
		return publishVault(temp, dest)
	}
	if securePath(dest, false) != nil {
		return errVault
	}
	if e := os.Rename(temp, dest); e != nil {
		return e
	}
	return syncDirectory(filepath.Dir(dest))
}
func terminationSignals() []os.Signal { return []os.Signal{os.Interrupt, syscall.SIGTERM} }
func stopChild(p *os.Process)         { _ = syscall.Kill(-p.Pid, syscall.SIGTERM) }

// Pdeathsig is bound to the parent OS thread. Keep that thread alive explicitly
// until the child is released, rather than relying on Go's thread pool lifetime.
func startOwnedProcess(cmd *exec.Cmd) (func(), error) {
	type result struct{ err error }
	ready := make(chan result, 1)
	release := make(chan struct{})
	finished := make(chan struct{})
	var once sync.Once
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(finished)
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true, Pdeathsig: syscall.SIGKILL}
		e := cmd.Start()
		ready <- result{e}
		if e != nil {
			return
		}
		<-release
		_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}()
	r := <-ready
	if r.err != nil {
		return nil, r.err
	}
	return func() { once.Do(func() { close(release); <-finished }) }, nil
}
