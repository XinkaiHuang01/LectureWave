package main

import (
	"context"
	"errors"
	"github.com/danieljoos/wincred"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func lockWorkspace(lock *os.File) error {
	return windows.LockFileEx(windows.Handle(lock.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}

const credentialTarget = keyService + "/bailian"

func readKey() ([]byte, error) {
	c, err := wincred.GetGenericCredential(credentialTarget)
	if errors.Is(err, wincred.ErrElementNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c.CredentialBlob, nil
}

func saveKey(key string) error {
	c := wincred.NewGenericCredential(credentialTarget)
	c.UserName = "bailian"
	c.Persist = wincred.PersistLocalMachine
	c.CredentialBlob = []byte(key)
	return c.Write()
}

func (a *App) mediaPath(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "bin", name+".exe")
}

func mediaCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
