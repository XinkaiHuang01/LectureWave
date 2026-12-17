package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceRoot(t *testing.T) {
	base := t.TempDir()
	check := func(want string) {
		t.Helper()
		got, err := workspaceRoot(base)
		if err != nil || got != filepath.Join(base, want) {
			t.Fatalf("workspaceRoot() = %q, %v; want %s", got, err, want)
		}
	}
	check("LectureWave")
	for _, name := range []string{"课声", "LectureWave"} {
		dir := filepath.Join(base, name)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "workspace.sqlite"), nil, 0600); err != nil {
			t.Fatal(err)
		}
		check(name)
	}
}
