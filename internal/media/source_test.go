package media

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

type sourceMeter struct {
	io.ReaderAt
	total int
}

func (m *sourceMeter) ReadAt(p []byte, off int64) (int, error) {
	n, err := m.ReaderAt.ReadAt(p, off)
	m.total += n
	return n, err
}

func TestSourceReadBudget(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sparse.m4a")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for _, size := range []int64{1, WholeSourceLimit, WholeSourceLimit + 1, 2 << 30, maxSize} {
		if err := f.Truncate(size); err != nil {
			t.Fatal(err)
		}
		m := &sourceMeter{ReaderAt: f}
		want, err := SourceDigest(m, size)
		if err != nil || int64(m.total) != min(size, WholeSourceLimit) {
			t.Fatal(size, m.total, err)
		}
		got, err := ReadSource(path, size)
		if err != nil || got != want {
			t.Fatal(size, err)
		}
	}
	if _, err := SourceDigest(bytes.NewReader([]byte("a")), WholeSourceLimit+1); err == nil {
		t.Fatal("partial sample accepted")
	}
}
