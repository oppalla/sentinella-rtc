//go:build linux

package main

import (
	"bufio"
	"bytes"
	"crypto/rand"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// The test executable always uses its own disposable key, never the service key.
func TestMain(m *testing.M) {
	syscall.Umask(0077) // fixtures create the same private state as the real service
	if os.Getenv("SENTINELLA_TEST_HELPER") == "1" {
		os.Exit(m.Run())
	}
	dir, e := os.MkdirTemp("", "sentinella-test-key-")
	if e != nil {
		os.Exit(2)
	}
	key := make([]byte, 32)
	_, e = rand.Read(key)
	if e == nil {
		e = os.WriteFile(filepath.Join(dir, "sentinella.key"), key, 0400)
	}
	wipe(key)
	if e != nil {
		os.RemoveAll(dir)
		os.Exit(2)
	}
	os.Setenv("CREDENTIALS_DIRECTORY", dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestLinuxDefaultsAreIndependent(t *testing.T) {
	t.Setenv("LOCALAPPDATA", t.TempDir())
	d, e := defaultDataDir()
	if e != nil || d != "/var/lib/sentinella-rtc" || vaultPath(d) != d+"/vault.enc" || tlsDirectory(d) != d || tlsVaultPath(tlsDirectory(d)) != d+"/tls.enc" {
		t.Fatal("Linux state mixed with Windows")
	}
}

func TestLinuxCredentialFailureIsClosed(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CREDENTIALS_DIRECTORY", dir)
	file := filepath.Join(dir, "sentinella.key")
	if _, e := protectSecret([]byte("fixture")); e == nil {
		t.Fatal("missing key accepted")
	}
	for _, size := range []int{0, 31, 33} {
		os.WriteFile(file, make([]byte, size), 0400)
		if _, e := credentialKey(); e == nil {
			t.Fatal("wrong size accepted")
		}
		os.Remove(file)
	}
	os.WriteFile(file, make([]byte, 32), 0644)
	if e := os.Chmod(file, 0644); e != nil {
		t.Fatal(e)
	} // independent of the caller's umask
	if _, e := credentialKey(); e == nil {
		t.Fatal("public mode accepted")
	}
	os.Remove(file)
	real := filepath.Join(dir, "real")
	os.WriteFile(real, make([]byte, 32), 0400)
	os.Symlink(real, file)
	if _, e := credentialKey(); e == nil {
		t.Fatal("key symlink accepted")
	}
	os.Remove(file)
	os.WriteFile(file, make([]byte, 32), 0400)
	if _, e := credentialKey(); e != nil {
		t.Fatal("private systemd credential refused")
	}
	t.Setenv("CREDENTIALS_DIRECTORY", "")
	if _, e := credentialKey(); e == nil {
		t.Fatal("implicit key fallback")
	}
}

func TestLinuxVaultNoOverwriteAndPrivatePaths(t *testing.T) {
	v, _ := testVault(t)
	dir := t.TempDir()
	if e := storeVault(dir, v); e != nil {
		t.Fatal(e)
	}
	file := vaultPath(dir)
	before, _ := os.ReadFile(file)
	if e := storeVault(dir, v); e == nil {
		t.Fatal("configured vault overwritten")
	}
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Fatal("existing vault changed")
	}
	if _, e := loadVault(dir); e != nil {
		t.Fatal("fresh vault unreadable")
	}
	os.Chmod(file, 0644)
	if _, e := loadVault(dir); e == nil {
		t.Fatal("public vault accepted")
	}
	os.Chmod(file, 0600)
	link := filepath.Join(t.TempDir(), "state")
	os.Symlink(dir, link)
	if _, e := loadVault(link); e == nil {
		t.Fatal("parent symlink accepted")
	}
	before[len(before)-1] ^= 1
	os.WriteFile(file, before, 0600)
	if _, e := loadVault(dir); e == nil {
		t.Fatal("tampered vault accepted")
	}
}

func TestLinuxPublishNoReplace(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	os.WriteFile(a, []byte("first"), 0600)
	os.WriteFile(b, []byte("keep"), 0600)
	if e := publishVault(a, b); e == nil {
		t.Fatal("atomic no-replace failed")
	}
	data, _ := os.ReadFile(b)
	if string(data) != "keep" {
		t.Fatal("destination replaced")
	}
	os.Remove(b)
	if e := publishVault(a, b); e != nil {
		t.Fatal(e)
	}
}

func TestLinuxTLSRefusesSymlinksAndBadMode(t *testing.T) {
	dir := t.TempDir()
	b, e := prepareTLS(dir, "127.0.0.1")
	if e != nil {
		t.Fatal(e)
	}
	file := tlsVaultPath(dir)
	os.Chmod(file, 0644)
	if _, e := prepareTLS(dir, "127.0.0.1"); e == nil {
		t.Fatal("public TLS vault accepted")
	}
	os.Chmod(file, 0600)
	other := t.TempDir()
	os.Symlink(file, tlsVaultPath(other))
	if _, e := prepareTLS(other, "127.0.0.1"); e == nil {
		t.Fatal("TLS symlink accepted")
	}
	got, e := prepareTLS(dir, "127.0.0.1")
	if e != nil || !bytes.Equal(b.Root, got.Root) {
		t.Fatal("CA did not persist")
	}
}

func TestLinuxOwnedProcessStops(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "30")
	release, e := startOwnedProcess(cmd)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	stopChild(cmd.Process)
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("child ignored service stop")
	}
}

func TestLinuxAbruptParentHelper(t *testing.T) {
	if os.Getenv("SENTINELLA_TEST_HELPER") != "1" {
		t.Skip("subprocess only")
	}
	cmd := exec.Command("/bin/sleep", "60")
	release, e := startOwnedProcess(cmd)
	if e != nil {
		t.Fatal(e)
	}
	defer release()
	fmt.Println("CHILD", cmd.Process.Pid)
	time.Sleep(60 * time.Second)
}
func TestLinuxAbruptParentLeavesNoRunningMotor(t *testing.T) {
	exe, e := os.Executable()
	if e != nil {
		t.Fatal(e)
	}
	p := exec.Command(exe, "-test.run=^TestLinuxAbruptParentHelper$")
	p.Env = append(os.Environ(), "SENTINELLA_TEST_HELPER=1")
	out, e := p.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Start(); e != nil {
		t.Fatal(e)
	}
	defer p.Process.Kill()
	line := make(chan string, 1)
	go func() {
		s := bufio.NewScanner(out)
		for s.Scan() {
			if strings.HasPrefix(s.Text(), "CHILD ") {
				line <- s.Text()
				return
			}
		}
		line <- ""
	}()
	var pid int
	select {
	case l := <-line:
		fields := strings.Fields(l)
		if len(fields) != 2 {
			t.Fatal("helper failed")
		}
		pid, _ = strconv.Atoi(fields[1])
	case <-time.After(8 * time.Second):
		t.Fatal("helper timed out")
	}
	defer syscall.Kill(pid, syscall.SIGKILL)
	p.Process.Kill()
	p.Wait()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		raw, e := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
		if os.IsNotExist(e) {
			return
		}
		s := string(raw)
		i := strings.LastIndex(s, ")")
		if i >= 0 && strings.HasPrefix(s[i+1:], " Z") {
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("motor remained running after parent SIGKILL")
}
