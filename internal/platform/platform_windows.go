package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"

	"github.com/danieljoos/wincred"
	"golang.org/x/sys/windows"
)

func LockWorkspace(lock *os.File) error {
	return windows.LockFileEx(windows.Handle(lock.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &windows.Overlapped{})
}

func readKey(account string) ([]byte, error) {
	c, err := wincred.GetGenericCredential(keyService + "/" + account)
	if errors.Is(err, wincred.ErrElementNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return c.CredentialBlob, nil
}

func (Credentials) SaveKey(account, key string) error {
	c := wincred.NewGenericCredential(keyService + "/" + account)
	c.UserName = account
	c.Persist = wincred.PersistLocalMachine
	c.CredentialBlob = []byte(key)
	return c.Write()
}

func MediaPath(name string) string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	return filepath.Join(filepath.Dir(exe), "bin", name+".exe")
}

func MediaCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	return cmd
}
