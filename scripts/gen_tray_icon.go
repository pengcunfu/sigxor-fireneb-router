//go:build ignore

// 生成 Fireneb Router 托盘图标：平面几何，对齐面板配色。
//
//	go run scripts/gen_tray_icon.go
//
// 写出 internal/tray/icon.ico 与 scripts/tray-icon-*.png 预览。
// 改图标后还需：copy /y internal\tray\icon.ico build\windows\icon.ico && make build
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

// 与面板 CSS 变量对齐，托盘略提亮以保证深色任务栏上可辨。
var (
	colBg    = rgb(0x10, 0x10, 0x0f)
	colNode  = rgb(0x39, 0x87, 0xe5) // --s1 路由节点
	colEmber = rgb(0xe8, 0x5d, 0x28) // 外焰
	colTip   = rgb(0xff, 0xc4, 0x3d) // 内焰
)

func rgb(r, g, b uint8) color.NRGBA { return color.NRGBA{R: r, G: g, B: b, A: 255} }

func main() {
	root, err := os.Getwd()
	if err != nil {
		fatal(err)
	}
	if filepath.Base(root) == "scripts" {
		root = filepath.Dir(root)
	}
	icoPath := filepath.Join(root, "internal", "tray", "icon.ico")
	previewDir := filepath.Join(root, "scripts")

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
	// 兼容旧预览文件名。
	_ = writePNG(filepath.Join(previewDir, "tray-icon-preview.png"), imgs[len(imgs)-1])

	ico, err := encodeICO(imgs)
	if err != nil {
		fatal(err)
	}
	if err := os.WriteFile(icoPath, ico, 0o644); err != nil {
		fatal(err)
	}
	fmt.Printf("ok  %s (%d bytes)\n", icoPath, len(ico))
}

func writePNG(path string, img image.Image) error {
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
	cx, cy := float64(big)/2, float64(big)/2

	// 圆角方底，托盘里轮廓更稳。
	half := float64(big) * 0.46
	radius := float64(big) * 0.22
	fillRoundedRect(img, cx-half, cy-half, cx+half, cy+half, radius, colBg)

	// 蓝色路由节点：实心圆，占满主体，保证 16px 仍是大色块。
	nodeR := float64(big) * 0.34
	fillCircle(img, cx, cy, nodeR, colNode)

	// 完整轮廓火焰（贝塞尔采样），外焰 + 内焰两层纯色。
	flameH := nodeR * 1.45
	drawFlamePath(img, cx, cy+nodeR*0.04, flameH, colEmber)
	if size >= 32 {
		drawFlamePath(img, cx, cy+nodeR*0.12, flameH*0.52, colTip)
	}

	return downscale(img, size)
}

// drawFlamePath 泪滴形火焰：左右两条三次贝塞尔，收成尖顶与圆底。
func drawFlamePath(img *image.NRGBA, cx, cy, h float64, c color.NRGBA) {
	w := h * 0.50
	top := [2]float64{cx, cy - h*0.50}
	bot := [2]float64{cx, cy + h*0.48}
	// 右侧：顶 → 底
	right := sampleCubic(top, [2]float64{cx + w*0.55, cy - h*0.15}, [2]float64{cx + w*0.70, cy + h*0.20}, bot, 10)
	// 左侧：底 → 顶（反向控制点）
	left := sampleCubic(bot, [2]float64{cx - w*0.70, cy + h*0.20}, [2]float64{cx - w*0.55, cy - h*0.15}, top, 10)
	pts := make([][2]float64, 0, len(right)+len(left))
	pts = append(pts, right...)
	pts = append(pts, left[1:]...) // 跳过重复的 bot
	fillPolygon(img, pts, c)
}

func sampleCubic(p0, p1, p2, p3 [2]float64, n int) [][2]float64 {
	out := make([][2]float64, 0, n+1)
	for i := 0; i <= n; i++ {
		t := float64(i) / float64(n)
		u := 1 - t
		a := u * u * u
		b := 3 * u * u * t
		c := 3 * u * t * t
		d := t * t * t
		out = append(out, [2]float64{
			a*p0[0] + b*p1[0] + c*p2[0] + d*p3[0],
			a*p0[1] + b*p1[1] + c*p2[1] + d*p3[1],
		})
	}
	return out
}

func fillRoundedRect(img *image.NRGBA, x0, y0, x1, y1, r float64, c color.NRGBA) {
	minX, maxX := int(math.Floor(x0)), int(math.Ceil(x1))
	minY, maxY := int(math.Floor(y0)), int(math.Ceil(y1))
	b := img.Bounds()
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
				continue
			}
			if insideRoundedRect(float64(x)+0.5, float64(y)+0.5, x0, y0, x1, y1, r) {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

func insideRoundedRect(px, py, x0, y0, x1, y1, r float64) bool {
	if px < x0 || px > x1 || py < y0 || py > y1 {
		return false
	}
	cx := clamp(px, x0+r, x1-r)
	cy := clamp(py, y0+r, y1-r)
	if (px >= x0+r && px <= x1-r) || (py >= y0+r && py <= y1-r) {
		return true
	}
	dx, dy := px-cx, py-cy
	return dx*dx+dy*dy <= r*r
}

func clamp(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func fillCircle(img *image.NRGBA, cx, cy, r float64, c color.NRGBA) {
	r2 := r * r
	minX, maxX := int(math.Floor(cx-r)), int(math.Ceil(cx+r))
	minY, maxY := int(math.Floor(cy-r)), int(math.Ceil(cy+r))
	b := img.Bounds()
	for y := minY; y <= maxY; y++ {
		for x := minX; x <= maxX; x++ {
			if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
				continue
			}
			dx := float64(x) + 0.5 - cx
			dy := float64(y) + 0.5 - cy
			if dx*dx+dy*dy <= r2 {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

func fillPolygon(img *image.NRGBA, pts [][2]float64, c color.NRGBA) {
	if len(pts) < 3 {
		return
	}
	minX, minY := pts[0][0], pts[0][1]
	maxX, maxY := minX, minY
	for _, p := range pts[1:] {
		if p[0] < minX {
			minX = p[0]
		}
		if p[0] > maxX {
			maxX = p[0]
		}
		if p[1] < minY {
			minY = p[1]
		}
		if p[1] > maxY {
			maxY = p[1]
		}
	}
	b := img.Bounds()
	for y := int(math.Floor(minY)); y <= int(math.Ceil(maxY)); y++ {
		for x := int(math.Floor(minX)); x <= int(math.Ceil(maxX)); x++ {
			if x < b.Min.X || x >= b.Max.X || y < b.Min.Y || y >= b.Max.Y {
				continue
			}
			if pointInPoly(float64(x)+0.5, float64(y)+0.5, pts) {
				img.SetNRGBA(x, y, c)
			}
		}
	}
}

func pointInPoly(x, y float64, pts [][2]float64) bool {
	n := len(pts)
	inside := false
	for i, j := 0, n-1; i < n; j, i = i, i+1 {
		xi, yi := pts[i][0], pts[i][1]
		xj, yj := pts[j][0], pts[j][1]
		intersect := ((yi > y) != (yj > y)) &&
			(x < (xj-xi)*(y-yi)/(yj-yi+1e-12)+xi)
		if intersect {
			inside = !inside
		}
	}
	return inside
}

func downscale(src *image.NRGBA, size int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, size, size))
	sw := src.Bounds().Dx() / size
	sh := src.Bounds().Dy() / size
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			var r, g, b, a, n uint32
			for dy := 0; dy < sh; dy++ {
				for dx := 0; dx < sw; dx++ {
					c := src.NRGBAAt(x*sw+dx, y*sh+dy)
					r += uint32(c.R)
					g += uint32(c.G)
					b += uint32(c.B)
					a += uint32(c.A)
					n++
				}
			}
			dst.SetNRGBA(x, y, color.NRGBA{
				R: uint8(r / n),
				G: uint8(g / n),
				B: uint8(b / n),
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
