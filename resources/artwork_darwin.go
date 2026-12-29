//go:build lecturewave_bundle

package resources

import (
	"os"
	"path/filepath"
)

// All Mach-O slices share the same signed resources, regardless of the
// working directory from which Finder or a terminal launched the app.
func ReadArtwork(name string) ([]byte, error) {
	exe, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return os.ReadFile(filepath.Join(filepath.Dir(exe), "..", "Resources", name))
}
