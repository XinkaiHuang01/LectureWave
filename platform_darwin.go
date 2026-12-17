package main

import (
	"context"
	"errors"
	"github.com/keybase/go-keychain"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
)

func platformReady() bool               { return true }
func lockWorkspace(lock *os.File) error { return unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func readKey() ([]byte, error)          { return keychain.GetGenericPassword(keyService, "bailian", "", "") }
func mediaCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, path, args...)
}
func keyItem() keychain.Item {
	item := keychain.NewItem()
	item.SetSecClass(keychain.SecClassGenericPassword)
	item.SetService(keyService)
	item.SetAccount("bailian")
	return item
}
func saveKey(key string) error {
	query := keyItem()
	item := keyItem()
	item.SetData([]byte(key))
	if err := keychain.AddItem(item); errors.Is(err, keychain.ErrorDuplicateItem) {
		data := keychain.NewItem()
		data.SetData([]byte(key))
		return keychain.UpdateItem(query, data)
	} else {
		return err
	}
}

func (a *App) mediaPath(name string) string {
	executable, _ := os.Executable()
	candidate := filepath.Join(filepath.Dir(executable), "..", "Resources", "bin", name)
	if _, e := os.Stat(candidate); e == nil {
		return candidate
	}
	candidate = filepath.Join("/opt/homebrew/bin", name)
	if _, e := os.Stat(candidate); e == nil {
		return candidate
	}
	return name
}
