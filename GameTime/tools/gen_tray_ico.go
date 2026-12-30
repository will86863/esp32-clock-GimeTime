//go:build ignore

// 生成高对比度系统托盘图标 assets/tray.ico（64/48/32/24/20/16 多尺寸 PNG-in-ICO）
// 彻底解决原单色纯白细线托盘图标在 Win11 浅色任务栏/浅色折叠托盘面板上发白看不清的问题。
// 用法：go run tools/gen_tray_ico.go [-preview out.png]
package main

import (
	"bytes"
	"encoding/binary"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"

	xdraw "golang.org/x/image/draw"
)

func clamp01(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func lerp(a, b, t float64) float64 {
	return a + (b-a)*t
}

// sdRoundedBox 计算点 p=(px,py) 到中心在 (cx,cy)、半宽高 (hx,hy)、圆角 r 的圆角矩形有符号距离。
func sdRoundedBox(px, py, cx, cy, hx, hy, r float64) float64 {
	qx := math.Abs(px-cx) - (hx - r)
	qy := math.Abs(py-cy) - (hy - r)
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	outside := math.Hypot(ox, oy)
	inside := math.Min(math.Max(qx, qy), 0)
	return outside + inside - r
}

// extractWhiteGlyphMask 从 512x512 appicon.png 中提取纯净白色手柄 alpha 蒙版，并做加粗膨胀，
// 确保缩小到 16x16 / 20x20 / 24x24 时白色手柄笔画饱满锐利。
func extractWhiteGlyphMask(src image.Image, dilateRadius int) *image.Alpha {
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	raw := image.NewAlpha(image.Rect(0, 0, w, h))

	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			// 仅取中心手柄区域，排除边缘抗锯齿与顶部高光
			nx := float64(x) / float64(w)
			ny := float64(y) / float64(h)
			if nx < 0.14 || nx > 0.86 || ny < 0.22 || ny > 0.80 {
				continue
			}
			r16, g16, b16, a16 := src.At(b.Min.X+x, b.Min.Y+y).RGBA()
			if a16 < 32768 {
				continue
			}
			rf := float64(r16) / 65535.0
			gf := float64(g16) / 65535.0
			bf := float64(b16) / 65535.0
			// 蓝色底的 R 分量很低（~0.02..0.28），纯白手柄处 R/G 显著升高
			whiteness := clamp01((math.Min(rf, gf) - 0.34) / 0.56)
			if bf < 0.65 {
				whiteness = 0
			}
			if whiteness > 0 {
				raw.SetAlpha(x, y, color.Alpha{A: uint8(math.Round(whiteness * 255))})
			}
		}
	}

	if dilateRadius <= 0 {
		return raw
	}

	out := image.NewAlpha(image.Rect(0, 0, w, h))
	r2 := float64(dilateRadius * dilateRadius)
	for y := 0; y < h; y++ {
		y0 := y - dilateRadius
		if y0 < 0 {
			y0 = 0
		}
		y1 := y + dilateRadius
		if y1 >= h {
			y1 = h - 1
		}
		for x := 0; x < w; x++ {
			x0 := x - dilateRadius
			if x0 < 0 {
				x0 = 0
			}
			x1 := x + dilateRadius
			if x1 >= w {
				x1 = w - 1
			}
			var maxA uint8
			for yy := y0; yy <= y1; yy++ {
				dy := float64(yy - y)
				for xx := x0; xx <= x1; xx++ {
					dx := float64(xx - x)
					dist2 := dx*dx + dy*dy
					if dist2 > r2 {
						continue
					}
					a := raw.AlphaAt(xx, yy).A
					if a == 0 {
						continue
					}
					// 边缘平滑衰减 1px，避免锯齿
					dist := math.Sqrt(dist2)
					edge := clamp01(float64(dilateRadius) + 0.6 - dist)
					cand := uint8(math.Round(float64(a) * edge))
					if cand > maxA {
						maxA = cand
					}
				}
			}
			out.SetAlpha(x, y, color.Alpha{A: maxA})
		}
	}
	return out
}

// renderHighResMaster 在 512x512 上渲染指定目标小尺寸优化过的托盘母版，再用 CatmullRom 高质量缩放到 targetSize。
func renderTraySize(glyphStrong, glyphMedium *image.Alpha, targetSize int) (*image.NRGBA, []byte, error) {
	const master = 512
	canvas := image.NewNRGBA(image.Rect(0, 0, master, master))

	// 小尺寸边缘留极窄抗锯齿余量，让徽章在托盘格子内更饱满醒目
	pad := 10.0
	if targetSize <= 20 {
		pad = 6.0
	} else if targetSize <= 24 {
		pad = 8.0
	}
	half := (float64(master) - pad*2) / 2.0
	cx, cy := float64(master)/2.0, float64(master)/2.0
	radius := half * 2.0 * 0.24
	borderPx := math.Max(14.0, float64(master)/float64(targetSize)*0.85)

	// 1. 绘制高对比度亮蓝圆角徽章 + 顶部玻璃高光 + 深蓝锐利描边（浅色背景不发灰、深色背景高亮通透）
	for y := 0; y < master; y++ {
		py := float64(y) + 0.5
		ny := clamp01((py - pad) / (half * 2))
		for x := 0; x < master; x++ {
			px := float64(x) + 0.5
			nx := clamp01((px - pad) / (half * 2))

			d := sdRoundedBox(px, py, cx, cy, half, half, radius)
			// 1.4px 超采样边缘抗锯齿
			cov := clamp01(0.5 - d/1.6)
			if cov <= 0 {
				continue
			}

			// 对角渐变：亮天蓝 #2A96FF -> 钴蓝 #1166E5 -> 深海蓝 #0747B0
			t := clamp01(nx*0.42 + ny*0.58)
			var r, g, b float64
			if t < 0.55 {
				u := t / 0.55
				r = lerp(0x2A, 0x11, u)
				g = lerp(0x96, 0x66, u)
				b = lerp(0xFF, 0xE5, u)
			} else {
				u := (t - 0.55) / 0.45
				r = lerp(0x11, 0x07, u)
				g = lerp(0x66, 0x47, u)
				b = lerp(0xE5, 0xB0, u)
			}

			// 上半部柔和液态玻璃高光
			if ny < 0.52 {
				glow := math.Pow(1.0-ny/0.52, 1.5) * 0.24
				r = lerp(r, 255, glow)
				g = lerp(g, 255, glow)
				b = lerp(b, 255, glow)
			}

			// 边缘内侧深蓝稳固描边，保证在纯白/米白 Win11 托盘弹窗上边界分明
			if d > -borderPx {
				rim := clamp01((d + borderPx) / borderPx) * 0.38
				r = lerp(r, 0x04, rim)
				g = lerp(g, 0x28, rim)
				b = lerp(b, 0x68, rim)
			}

			canvas.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(r)),
				G: uint8(math.Round(g)),
				B: uint8(math.Round(b)),
				A: uint8(math.Round(cov * 255)),
			})
		}
	}

	// 2. 叠加放大且加粗后的纯白手柄蒙版（带细微深蓝投影提升立体锐度）
	glyph := glyphMedium
	zoom := 1.13
	if targetSize <= 20 {
		glyph = glyphStrong
		zoom = 1.20
	} else if targetSize <= 24 {
		glyph = glyphStrong
		zoom = 1.17
	}

	scaledW := int(math.Round(float64(master) * zoom))
	scaledGlyph := image.NewAlpha(image.Rect(0, 0, scaledW, scaledW))
	xdraw.CatmullRom.Scale(scaledGlyph, scaledGlyph.Bounds(), glyph, glyph.Bounds(), xdraw.Over, nil)
	off := (scaledW - master) / 2
	shadowShift := int(math.Round(float64(master) / float64(targetSize) * 0.55))

	// 先叠一层极柔和深海蓝底影增强对比
	for y := 0; y < master; y++ {
		sy := y + off - shadowShift
		if sy < 0 || sy >= scaledW {
			continue
		}
		for x := 0; x < master; x++ {
			sx := x + off
			if sx < 0 || sx >= scaledW {
				continue
			}
			ga := float64(scaledGlyph.AlphaAt(sx, sy).A) / 255.0
			if ga <= 0.02 {
				continue
			}
			bg := canvas.NRGBAAt(x, y)
			if bg.A == 0 {
				continue
			}
			sh := ga * 0.32
			canvas.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(lerp(float64(bg.R), 3, sh))),
				G: uint8(math.Round(lerp(float64(bg.G), 32, sh))),
				B: uint8(math.Round(lerp(float64(bg.B), 92, sh))),
				A: bg.A,
			})
		}
	}

	// 再叠纯白高亮手柄字形
	for y := 0; y < master; y++ {
		sy := y + off
		if sy < 0 || sy >= scaledW {
			continue
		}
		for x := 0; x < master; x++ {
			sx := x + off
			if sx < 0 || sx >= scaledW {
				continue
			}
			ga := float64(scaledGlyph.AlphaAt(sx, sy).A) / 255.0
			if ga <= 0.01 {
				continue
			}
			bg := canvas.NRGBAAt(x, y)
			if bg.A == 0 {
				continue
			}
			wgt := clamp01(ga * 1.06)
			canvas.SetNRGBA(x, y, color.NRGBA{
				R: uint8(math.Round(lerp(float64(bg.R), 255, wgt))),
				G: uint8(math.Round(lerp(float64(bg.G), 255, wgt))),
				B: uint8(math.Round(lerp(float64(bg.B), 255, wgt))),
				A: bg.A,
			})
		}
	}

	// 3. CatmullRom 缩放到目标像素尺寸
	dst := image.NewNRGBA(image.Rect(0, 0, targetSize, targetSize))
	xdraw.CatmullRom.Scale(dst, dst.Bounds(), canvas, canvas.Bounds(), xdraw.Over, nil)

	var buf bytes.Buffer
	if err := png.Encode(&buf, dst); err != nil {
		return nil, nil, err
	}
	return dst, buf.Bytes(), nil
}

type icoEntry struct {
	size int
	img  *image.NRGBA
	png  []byte
}

func buildICO(entries []icoEntry) []byte {
	count := len(entries)
	var out bytes.Buffer
	_ = binary.Write(&out, binary.LittleEndian, uint16(0))
	_ = binary.Write(&out, binary.LittleEndian, uint16(1))
	_ = binary.Write(&out, binary.LittleEndian, uint16(count))

	offset := uint32(6 + 16*count)
	for _, e := range entries {
		w := uint8(e.size)
		if e.size >= 256 {
			w = 0
		}
		out.WriteByte(w)
		out.WriteByte(w)
		out.WriteByte(0)
		out.WriteByte(0)
		_ = binary.Write(&out, binary.LittleEndian, uint16(1))
		_ = binary.Write(&out, binary.LittleEndian, uint16(32))
		_ = binary.Write(&out, binary.LittleEndian, uint32(len(e.png)))
		_ = binary.Write(&out, binary.LittleEndian, offset)
		offset += uint32(len(e.png))
	}
	for _, e := range entries {
		out.Write(e.png)
	}
	return out.Bytes()
}

func writePreview(path string, entries []icoEntry) error {
	const w, h = 440, 190
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	// 上半模拟用户截图中的 Win11 浅米白亚克力托盘背景 (#EEF0E5)，下半模拟深色任务栏 (#181B22)
	for y := 0; y < h; y++ {
		bg := color.NRGBA{R: 0xEE, G: 0xF0, B: 0xE5, A: 255}
		if y >= h/2 {
			bg = color.NRGBA{R: 0x18, G: 0x1B, B: 0x22, A: 255}
		}
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, bg)
		}
	}

	curX := 24
	for _, e := range entries {
		topLight := (h/2 - e.size) / 2
		topDark := h/2 + (h/2-e.size)/2
		xdraw.Draw(img, image.Rect(curX, topLight, curX+e.size, topLight+e.size), e.img, image.Point{}, xdraw.Over)
		xdraw.Draw(img, image.Rect(curX, topDark, curX+e.size, topDark+e.size), e.img, image.Point{}, xdraw.Over)
		curX += e.size + 26
	}

	f, err := os.Create(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return png.Encode(f, img)
}

func main() {
	previewPath := flag.String("preview", "", "optional preview png output path")
	flag.Parse()

	srcFile, err := os.Open(filepath.Join("assets", "appicon.png"))
	if err != nil {
		panic(err)
	}
	defer srcFile.Close()

	srcImg, err := png.Decode(srcFile)
	if err != nil {
		panic(err)
	}

	glyphStrong := extractWhiteGlyphMask(srcImg, 7)
	glyphMedium := extractWhiteGlyphMask(srcImg, 4)

	sizes := []int{64, 48, 32, 24, 20, 16}
	entries := make([]icoEntry, 0, len(sizes))
	for _, sz := range sizes {
		im, buf, err := renderTraySize(glyphStrong, glyphMedium, sz)
		if err != nil {
			panic(err)
		}
		entries = append(entries, icoEntry{size: sz, img: im, png: buf})
	}

	icoBytes := buildICO(entries)
	outPath := filepath.Join("assets", "tray.ico")
	if err := os.WriteFile(outPath, icoBytes, 0o644); err != nil {
		panic(err)
	}
	fmt.Printf("assets/tray.ico 生成完成：%d 个尺寸 (%v)，共 %d 字节\n", len(entries), sizes, len(icoBytes))

	if *previewPath != "" {
		if err := writePreview(*previewPath, entries); err != nil {
			panic(err)
		}
		fmt.Printf("预览图已输出：%s\n", *previewPath)
	}
}
