// Package app runs the desktop interface and coordinates the local workspace and background tasks.
package app

import (
	"context"
	"errors"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo"

	"local/lecturewave/internal/platform"
)

func legacyPath() string {
	if path, ok := os.LookupEnv("LECTURE_WAVE_DESKTOP_LEGACY"); ok {
		return path
	}
	executable, _ := os.Executable()
	bundle := filepath.Clean(filepath.Join(filepath.Dir(executable), "..", ".."))
	if strings.HasSuffix(bundle, ".app") {
		return filepath.Join(filepath.Dir(bundle), "课声", ".data", "workspace.sqlite")
	}
	return ""
}

// Keep the same database and lock for installations created before the rename.
func workspaceRoot(base string) (string, error) {
	for _, name := range []string{"LectureWave", "课声"} {
		path := filepath.Join(base, name)
		if _, err := os.Stat(filepath.Join(path, "workspace.sqlite")); err == nil {
			return path, nil
		} else if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
	}
	return filepath.Join(base, "LectureWave"), nil
}

// Run initializes the local workspace and owns the native application lifecycle.
func Run() {
	root := os.Getenv("LECTURE_WAVE_DESKTOP_DATA")
	if root == "" {
		base, e := os.UserConfigDir()
		if e != nil {
			log.Fatal(e)
		}
		root, e = workspaceRoot(base)
		if e != nil {
			log.Fatal(e)
		}
	}
	mygo.App.SetPath(mygo.PathUserData, root)
	if e := os.MkdirAll(root, 0700); e != nil {
		log.Fatal(e)
	}
	lock, e := os.OpenFile(filepath.Join(root, "app.lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		log.Fatal(e)
	}
	defer lock.Close()
	if e = platform.LockWorkspace(lock); e != nil {
		log.Fatal("LectureWave 已经在运行。")
	}
	db, e := openStore(root)
	if e != nil {
		log.Fatal(e)
	}
	defer db.Close()
	if e = migrate(db, legacyPath()); e != nil {
		log.Printf("网页历史迁移未完成：%v", e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	a := &App{db: db, root: root, vault: platform.Credentials{}, ctx: ctx, cancel: cancel, running: map[string]context.CancelFunc{}, wake: make(chan struct{}, 1)}
	mygo.App.WhenReady(func() { openStudio(a) })
	mygo.App.OnWillQuit(func(_ *mygo.QuitEvent) { a.cancel() })
	if e = mygo.App.Run(); e != nil {
		log.Print(e)
	}
	a.cancel()
	a.wg.Wait()
}
