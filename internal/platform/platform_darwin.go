package platform

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/keybase/go-keychain"
	"golang.org/x/sys/unix"
)

func LockWorkspace(lock *os.File) error { return unix.Flock(int(lock.Fd()), unix.LOCK_EX|unix.LOCK_NB) }
func readKey(account string) ([]byte, error) {
	return keychain.GetGenericPassword(keyService, account, "", "")
}

func MediaCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	return exec.CommandContext(ctx, path, args...)
}

func keyItem(account string) keychain.Item {
	item := keychain.NewItem()
	item.SetSecClass(keychain.SecClassGenericPassword)
	item.SetService(keyService)
	item.SetAccount(account)
	return item
}

func (Credentials) SaveKey(account, key string) error {
	query := keyItem(account)
	item := keyItem(account)
	item.SetData([]byte(key))
	if err := keychain.AddItem(item); errors.Is(err, keychain.ErrorDuplicateItem) {
		data := keychain.NewItem()
		data.SetData([]byte(key))
		return keychain.UpdateItem(query, data)
	} else {
		return err
	}
}

func MediaPath(name string) string {
	executable, _ := os.Executable()
	candidate := filepath.Join(filepath.Dir(executable), "..", "Helpers", name)
	if _, e := os.Stat(candidate); e == nil {
		return candidate
	}
	candidate = filepath.Join("/opt/homebrew/bin", name)
	if _, e := os.Stat(candidate); e == nil {
		return candidate
	}
	return name
}
