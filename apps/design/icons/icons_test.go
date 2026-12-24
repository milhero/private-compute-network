package icons

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/milhero/private-compute-network/apps/design/tokens"
)

// The icons are committed; they must match the drawing and tokens.json.
func TestFilesMatch(t *testing.T) {
	set, err := tokens.Load("../tokens.json")
	if err != nil {
		t.Fatal(err)
	}
	files, err := Files(set)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range files {
		got, err := os.ReadFile(filepath.Join("../../..", name))
		if err != nil {
			t.Error(err)
			continue
		}
		same := bytes.Equal(got, want)
		switch filepath.Ext(name) {
		case ".png": // Go may compress the same picture differently one day
			same = bytes.Equal(pixels(t, got), pixels(t, want))
		case ".ico", ".icns":
			same = bytes.Equal(head(got), head(want))
		}
		if !same {
			t.Errorf("%s does not match its drawing; run make icons", name)
		}
	}
}

// head is the part of an icon file before its first PNG.
func head(b []byte) []byte {
	if strings.HasPrefix(string(b), "icns") {
		b = b[8:] // the length of the file
	} else {
		b = b[6+16*8:] // sizes and places
	}
	before, _, _ := bytes.Cut(b, []byte("\x89PNG"))
	return before[:max(0, len(before)-8)]
}

func pixels(t *testing.T, b []byte) []byte {
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img.(*image.NRGBA).Pix
}

// The ring opens toward the upper right: mirrored there it stays the same, and it fills the icon.
func TestStatusFillsItsSquare(t *testing.T) {
	for _, n := range []int{16, 20, 24, 32, 64} {
		img := Status(n, "#000000", "#000000", "#000000", Idle, false).Render(n, 0)
		for y := range n {
			for x := range n {
				a, b := img.NRGBAAt(x, y).A, img.NRGBAAt(n-1-y, n-1-x).A
				if math.Abs(float64(a)-float64(b)) > 8 { // down a pixel the coverage is sampled, along a line it is exact
					t.Fatalf("%d pixels: %d,%d has %d, its mirror image %d", n, x, y, a, b)
				}
			}
		}
		if a := img.NRGBAAt(0, n/2).A; a < 128 {
			t.Errorf("%d pixels: the ring does not reach the edge (%d)", n, a)
		}
		if a := img.NRGBAAt(n/2, n/2).A; a != 255 {
			t.Errorf("%d pixels: the hub is not filled (%d)", n, a)
		}
	}
}

// Without colors every state still looks different from the others.
func TestStatesDifferInOneColor(t *testing.T) {
	const n = 18
	seen := map[string]State{}
	for _, state := range []State{Idle, Computing, Paused, Problem} {
		pix := string(Status(16, "#000000", "#000000", "#000000", state, state != Computing).Render(n, 1.0/18).Pix)
		if other, ok := seen[pix]; ok {
			t.Errorf("states %d and %d look the same", other, state)
		}
		seen[pix] = state
	}
}

func TestTileHasRoundCorners(t *testing.T) {
	for _, n := range []int{16, 32, 256} {
		img := App(n).Render(n, 0)
		if a := img.NRGBAAt(0, 0).A; a > 40 {
			t.Errorf("%d pixels: corner has %d", n, a)
		}
		if a := img.NRGBAAt(n/2, 0).A; a != 255 {
			t.Errorf("%d pixels: the tile does not reach the edge (%d)", n, a)
		}
	}
}
