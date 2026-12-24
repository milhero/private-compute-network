package icons

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/png"
	"path"

	"github.com/milhero/private-compute-network/apps/design/tokens"
)

// Where the icons go, from the repository root.
const (
	windowsAssets = "apps/windows/PCN.Tray/Assets"
	macResources  = "apps/macos/Resources"
	homeAssistant = "custom_components/pcn/brand"
)

// Files are the contents of every icon file by its path from the repository root.
func Files(set tokens.Set) (map[string][]byte, error) {
	files := map[string][]byte{}
	picture := func(name string, img image.Image) error {
		var b bytes.Buffer
		err := png.Encode(&b, img)
		files[name] = b.Bytes()
		return err
	}

	svg := App(grid).SVG()
	for _, name := range []string{"apps/design/logo/app.svg", "cli/icons/app.svg", "internal/ui/web/icon.svg"} {
		files[name] = svg
	}

	// The app icon at every size Windows asks for.
	var frames []*image.NRGBA
	for _, pixels := range []int{16, 20, 24, 32, 40, 48, 64, 256} {
		frames = append(frames, App(pixels).Render(pixels, 0))
	}
	ico, err := packICO(frames)
	if err != nil {
		return nil, err
	}
	files[path.Join(windowsAssets, "AppIcon.ico")] = ico
	for name, pixels := range map[string]int{
		path.Join(windowsAssets, "AppIcon.png"): 256,
		path.Join(homeAssistant, "icon.png"):    256,
		path.Join(homeAssistant, "icon@2x.png"): 512,
	} {
		if err := picture(name, App(pixels).Render(pixels, 0)); err != nil {
			return nil, err
		}
	}

	// The tray: the ink of the taskbar, and a color only while something happens or went wrong.
	for _, bar := range []struct{ name, ink, accent, failure string }{
		{"light", set.Tray.OnLight, set.Meaning.Accent.Light, set.Meaning.Failure.Light},
		{"dark", set.Tray.OnDark, set.Meaning.Accent.Dark, set.Meaning.Failure.Dark},
	} {
		for name, s := range map[string]struct {
			lit, sign string
			state     State
		}{
			"idle":      {bar.ink, bar.ink, Idle},
			"computing": {bar.accent, bar.ink, Computing},
			"paused":    {bar.ink, bar.ink, Paused},
			"error":     {bar.ink, bar.failure, Problem},
		} {
			frames = nil
			for _, pixels := range []int{16, 20, 24, 32, 40, 48, 64} {
				frames = append(frames, Status(pixels, bar.ink, s.lit, s.sign, s.state, false).Render(pixels, 0))
			}
			if files[path.Join(windowsAssets, "Tray", name+"-"+bar.name+".ico")], err = packICO(frames); err != nil {
				return nil, err
			}
		}
	}

	// The menu bar: macOS colors the image itself, only its alpha counts. The computer is filled while
	// something computes.
	for name, state := range map[string]State{"idle": Idle, "computing": Computing, "paused": Paused, "problem": Problem} {
		const ink = "#000000"
		for suffix, pixels := range map[string]int{"": 18, "@2x": 36} {
			img := Status(pixels*8/9, ink, ink, ink, state, state != Computing).Render(pixels, 1.0/18)
			if err := picture(path.Join(macResources, "MenuBar", name+suffix+".png"), img); err != nil {
				return nil, err
			}
		}
	}
	files[path.Join(macResources, "AppIcon.icns")], err = packICNS(func(pixels int) *image.NRGBA {
		// Apple's grid: a tile of 824 in the middle of 1024.
		img := App(pixels).Render(pixels, 100.0/1024)
		if pixels >= 64 {
			img = shadow(img)
		}
		return img
	})
	return files, err
}

// packICO writes a Windows icon: bitmaps up to 64 pixels, which every Windows API reads, and PNG above.
func packICO(frames []*image.NRGBA) ([]byte, error) {
	le := binary.LittleEndian
	head := le.AppendUint16(le.AppendUint16(le.AppendUint16(nil, 0), 1), uint16(len(frames)))
	var body []byte
	for _, f := range frames {
		n := f.Rect.Dx()
		data := bitmap(f)
		if n > 64 {
			var b bytes.Buffer
			if err := png.Encode(&b, f); err != nil {
				return nil, err
			}
			data = b.Bytes()
		}
		head = append(head, byte(n), byte(n), 0, 0) // 256 is written as 0
		head = le.AppendUint16(le.AppendUint16(head, 1), 32)
		head = le.AppendUint32(head, uint32(len(data)))
		head = le.AppendUint32(head, uint32(6+16*len(frames)+len(body)))
		body = append(body, data...)
	}
	return append(head, body...), nil
}

// bitmap is a frame as a 32-bit bitmap from the bottom up, followed by an empty mask.
func bitmap(f *image.NRGBA) []byte {
	le := binary.LittleEndian
	n := f.Rect.Dx()
	var b []byte
	for _, v := range []uint32{40, uint32(n), uint32(2 * n), 1 | 32<<16, 0, uint32(n * n * 4), 0, 0, 0, 0} {
		b = le.AppendUint32(b, v)
	}
	for y := n - 1; y >= 0; y-- {
		for x := range n {
			c := f.NRGBAAt(x, y)
			b = append(b, c.B, c.G, c.R, c.A)
		}
	}
	return append(b, make([]byte, (n+31)/32*4*n)...)
}

// packICNS writes a Mac icon with the sizes from 16 to 512 points, at one and two pixels per point.
func packICNS(draw func(pixels int) *image.NRGBA) ([]byte, error) {
	var body []byte
	add := func(kind string, data []byte) {
		body = binary.BigEndian.AppendUint32(append(body, kind...), uint32(8+len(data)))
		body = append(body, data...)
	}
	add("ic04", channels(draw(16)))
	add("ic05", channels(draw(32)))
	for _, f := range []struct {
		kinds  []string
		pixels int
	}{{[]string{"ic11"}, 32}, {[]string{"ic12"}, 64}, {[]string{"ic07"}, 128}, {[]string{"ic13", "ic08"}, 256}, {[]string{"ic14", "ic09"}, 512}, {[]string{"ic10"}, 1024}} {
		var b bytes.Buffer
		if err := png.Encode(&b, draw(f.pixels)); err != nil {
			return nil, err
		}
		for _, kind := range f.kinds {
			add(kind, b.Bytes())
		}
	}
	return append(binary.BigEndian.AppendUint32([]byte("icns"), uint32(8+len(body))), body...), nil
}

// channels is how an .icns holds its two smallest images: alpha, red, green and blue one after the other, each
// in runs of up to 128 bytes that a count precedes.
func channels(f *image.NRGBA) []byte {
	b := []byte("ARGB")
	for _, c := range []int{3, 0, 1, 2} {
		var plane []byte
		for i := c; i < len(f.Pix); i += 4 {
			plane = append(plane, f.Pix[i])
		}
		for len(plane) > 0 {
			n := min(128, len(plane))
			b = append(append(b, byte(n-1)), plane[:n]...)
			plane = plane[n:]
		}
	}
	return b
}
