//go:build ignore

// 根据 frontend/public/favicon.svg 生成程序图标（托盘 / 任务栏 / Wails appicon）。
//
//	go run tools/gen-tray-icon/main.go
//
// 写出：
//   - internal/tray/icon.ico
//   - build/windows/icon.ico
//   - build/appicon.png
//   - tools/gen-tray-icon/tray-icon-*.png 预览
package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

// 与 frontend/public/favicon.svg 一致（viewBox 0 0 1024 1024）。
var (
	colCyan = rgb(0x3b, 0xdb, 0xff)
	colBlue = rgb(0x1c, 0x95, 0xff)
	colDeep = rgb(0x0f, 0x6a, 0xff)
)

func rgb(r, g, b uint8) color.NRGBA { return color.NRGBA{R: r, G: g, B: b, A: 255} }

func main() {
	root, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	if base := filepath.Base(root); base == "gen-tray-icon" {
		root = filepath.Dir(filepath.Dir(root))
	} else if base == "tools" {
		root = filepath.Dir(root)
	}

	previewDir := filepath.Join(root, "tools", "gen-tray-icon")
	trayICO := filepath.Join(root, "internal", "tray", "icon.ico")
	winICO := filepath.Join(root, "build", "windows", "icon.ico")
	appIcon := filepath.Join(root, "build", "appicon.png")

	sizes := []int{16, 32, 48, 256}
	imgs := make([]image.Image, len(sizes))
	for i, s := range sizes {
		imgs[i] = renderIcon(s)
		p := filepath.Join(previewDir, fmt.Sprintf("tray-icon-%d.png", s))
		if err := writePNG(p, imgs[i]); err != nil {
			fatal(err)
		}
		fmt.Printf("ok  %s\n", p)
	}
	_ = writePNG(filepath.Join(previewDir, "tray-icon-preview.png"), imgs[len(imgs)-1])

	ico, err := encodeICO(imgs)
	if err != nil {
		fatal(err)
	}
	for _, p := range []string{trayICO, winICO} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			fatal(err)
		}
		if err := os.WriteFile(p, ico, 0o644); err != nil {
			fatal(err)
		}
		fmt.Printf("ok  %s (%d bytes)\n", p, len(ico))
	}

	app := renderIcon(1024)
	if err := writePNG(appIcon, app); err != nil {
		fatal(err)
	}
	fmt.Printf("ok  %s\n", appIcon)
}

func writePNG(path string, img image.Image) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func fatal(err error) {
	fmt.Fprintf(os.Stderr, "error: %v\n", err)
	os.Exit(1)
}

func renderIcon(size int) image.Image {
	const ss = 4
	big := size * ss
	img := image.NewNRGBA(image.Rect(0, 0, big, big))

	// favicon viewBox 约 192..840，略收边距让小尺寸更满。
	const (
		vbMin = 160.0
		vbMax = 864.0
	)
	scale := float64(big) / (vbMax - vbMin)
	mapX := func(x float64) float64 { return (x - vbMin) * scale }
	mapY := func(y float64) float64 { return (y - vbMin) * scale }
	mapR := func(r float64) float64 { return r * scale }

	// 绘制顺序与 SVG path 一致。
	fillCircle(img, mapX(655.26), mapY(636.88), mapR(185.74), colCyan)
	fillCircle(img, mapX(655.26), mapY(388.12), mapR(185.74), colBlue)
	fillCircle(img, mapX(377.74), mapY(636.88), mapR(185.74), colBlue)
	fillCircle(img, mapX(377.74), mapY(388.12), mapR(185.74), colCyan)

	fillEllipse(img, mapX(656.23), mapY(512.5), mapR(137.94), mapR(61.36), colDeep)
	fillEllipse(img, mapX(378.72), mapY(512.5), mapR(137.94), mapR(61.36), colDeep)
	fillEllipse(img, mapX(517.47), mapY(636.88), mapR(46.99), mapR(123.47), colDeep)
	fillEllipse(img, mapX(517.47), mapY(388.12), mapR(46.99), mapR(123.47), colDeep)

	return downscale(img, size)
}

func fillCircle(img *image.NRGBA, cx, cy, r float64, c color.NRGBA) {
	fillEllipse(img, cx, cy, r, r, c)
}

func fillEllipse(img *image.NRGBA, cx, cy, rx, ry float64, c color.NRGBA) {
	if rx <= 0 || ry <= 0 {
		return
	}
	minX, maxX := int(math.Floor(cx-rx)), int(math.Ceil(cx+rx))
	minY, maxY := int(math.Floor(cy-ry)), int(math.Ceil(cy+ry))
	b := img.Bounds()
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
				continue
			}
			dx := (float64(x) + 0.5 - cx) / rx
			dy := (float64(y) + 0.5 - cy) / ry
			if dx*dx+dy*dy <= 1 {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

func downscale(src *image.NRGBA, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	sw := src.Bounds().Dx() / size
	sh := src.Bounds().Dy() / size
	if sw < 1 {
		sw = 1
	}
	if sh < 1 {
		sh = 1
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a, n uint32
			for dy := 0; dy < sh; dy++ {
				for dx := 0; dx < sw; dx++ {
					c := src.NRGBAAt(x*sw+dx, y*sh+dy)
					r += uint32(c.R) * uint32(c.A)
					g += uint32(c.G) * uint32(c.A)
					b += uint32(c.B) * uint32(c.A)
					a += uint32(c.A)
					n++
				}
			}
			if a == 0 {
				dst.SetNRGBA(x, y, color.NRGBA{})
				continue
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r / a),
				G: uint8(g / a),
				B: uint8(b / a),
				A: uint8(a / n),
			})
		}
	}
	return dst
}

func encodeICO(imgs []image.Image) ([]byte, error) {
	type entry struct {
		w, h uint8
		png  []byte
	}
	entries := make([]entry, 0, len(imgs))
	for _, im := range imgs {
		var buf bytes.Buffer
		if err := png.Encode(&buf, im); err != nil {
			return nil, err
		}
		b := im.Bounds()
		w, h := b.Dx(), b.Dy()
		if w > 256 || h > 256 {
			return nil, fmt.Errorf("ico size too large: %dx%d", w, h)
		}
		wb, hb := uint8(w), uint8(h)
		if w == 256 {
			wb = 0
		}
		if h == 256 {
			hb = 0
		}
		entries = append(entries, entry{w: wb, h: hb, png: buf.Bytes()})
	}

	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	_ = binary.Write(&out, binary.LittleEndian, uint16(len(entries)))

	offset := 6 + 16*len(entries)
	for _, e := range entries {
		out.WriteByte(e.w)
		out.WriteByte(e.h)
		out.WriteByte(0)
		out.WriteByte(0)
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(e.png)))
		_ = binary.Write(&out, binary.LittleEndian, uint32(offset))
		offset += len(e.png)
	}
	for _, e := range entries {
		out.Write(e.png)
	}
	return out.Bytes(), nil
}
