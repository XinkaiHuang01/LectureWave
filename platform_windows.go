package main

import (
	"context"
	"errors"
	"github.com/danieljoos/wincred"
	"github.com/egoist/mygo"
	"golang.org/x/sys/windows"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
)

func platformReady() bool {
	if mygo.WebViewAvailable() {
		return true
	}
	msg, _ := windows.UTF16PtrFromString("请先安装 Microsoft Edge WebView2 运行时，然后重新打开 LectureWave。\nhttps://developer.microsoft.com/microsoft-edge/webview2/")
	title, _ := windows.UTF16PtrFromString("LectureWave")
	windows.MessageBox(0, msg, title, windows.MB_ICONERROR)
	return false
}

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
