//go:build ignore

// Run with go run scripts/icons.go from the project root on macOS.
package main

import (
	"fmt"
	"image/color"
	"image/png"
	"log"
	"os"
	"os/exec"
	"path/filepath"

	"github.com/egoist/mygo/ui"
)

func check(err error) {
	if err != nil {
		log.Fatal(err)
	}
}

func main() {
	const dir = "build/AppIcon.iconset"
	check(os.MkdirAll(dir, 0755))
	svg, err := os.ReadFile("resources/icon.svg")
	check(err)
	icon := ui.MustParseSVG(svg)
	render := func(n int, path string) {
		f, err := os.Create(path)
		check(err)
		check(png.Encode(f, icon.Image(n, n, color.Black)))
		check(f.Close())
	}
	for _, n := range []int{16, 32, 128, 256, 512} {
		name := filepath.Join(dir, fmt.Sprintf("icon_%dx%d", n, n))
		render(n, name+".png")
		render(n*2, name+"@2x.png")
	}
	render(1024, "resources/icon.png")
	cmd := exec.Command("iconutil", "-c", "icns", dir, "-o", "resources/macos/AppIcon.icns")
	cmd.Stderr = os.Stderr
	check(cmd.Run())
}
