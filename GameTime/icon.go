package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// ============================================================
// exe 高清图标提取（PrivateExtractIconsW 128px 优先 + SHGetFileInfoW / ExtractIconExW 兜底）
//
// 全程纯 Go 系统调用，无 CGO、无外部依赖，结果按归一化路径内存缓存。
// ============================================================

var (
	shell32 = syscall.NewLazyDLL("shell32.dll")
	user32  = syscall.NewLazyDLL("user32.dll")
	gdi32   = syscall.NewLazyDLL("gdi32.dll")

	procSHGetFileInfoW      = shell32.NewProc("SHGetFileInfoW")
	procExtractIconExW      = shell32.NewProc("ExtractIconExW")
	procPrivateExtractIcons = user32.NewProc("PrivateExtractIconsW")
	procDestroyIcon         = user32.NewProc("DestroyIcon")
	procGetIconInfo         = user32.NewProc("GetIconInfo")
	procGetObjectW          = gdi32.NewProc("GetObjectW")
	procGetDIBits           = gdi32.NewProc("GetDIBits")
	procDeleteObject        = gdi32.NewProc("DeleteObject")
	procCreateCompatDC      = gdi32.NewProc("CreateCompatibleDC")
	procDeleteDC            = gdi32.NewProc("DeleteDC")
)

const (
	shgfiIcon      = 0x000000100
	shgfiLargeIcon = 0x000000000
)

type shFileInfoW struct {
	HIcon         syscall.Handle
	IIcon         int32
	DwAttributes  uint32
	SzDisplayName [260]uint16
	SzTypeName    [80]uint16
}

type iconInfo struct {
	FIcon    int32
	XHotspot uint32
	YHotspot uint32
	HbmMask  syscall.Handle
	HbmColor syscall.Handle
}

type bitmap struct {
	BmType       int32
	BmWidth      int32
	BmHeight     int32
	BmWidthBytes int32
	BmPlanes     uint16
	BmBitsPixel  uint16
	BmBits       uintptr
}

type bitmapInfoHeader struct {
	BiSize          uint32
	BiWidth         int32
	BiHeight        int32
	BiPlanes        uint16
	BiBitCount      uint16
	BiCompression   uint32
	BiSizeImage     uint32
	BiXPelsPerMeter int32
	BiYPelsPerMeter int32
	BiClrUsed       uint32
	BiClrImportant  uint32
}

type rgbQuad struct {
	Blue     byte
	Green    byte
	Red      byte
	Reserved byte
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]rgbQuad
}

var (
	iconCacheMu     sync.Mutex
	iconCache       = map[string]string{}
	iconDiskDirOnce sync.Once
	iconDiskDirPath string
)

func iconDiskCacheDir() string {
	iconDiskDirOnce.Do(func() {
		dir := filepath.Join(appDataDir(), "icon_cache")
		if os.MkdirAll(dir, 0o755) == nil {
			iconDiskDirPath = dir
			go func() {
				time.Sleep(15 * time.Second)
				pruneStaleIconDiskCache(dir, 60*24*time.Hour)
			}()
		}
	})
	return iconDiskDirPath
}

func pruneStaleIconDiskCache(dir string, maxAge time.Duration) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	cutoff := time.Now().Add(-maxAge)
	for _, ent := range entries {
		if ent.IsDir() || !strings.HasSuffix(strings.ToLower(ent.Name()), ".b64") {
			continue
		}
		if info, err := ent.Info(); err == nil && info.ModTime().Before(cutoff) {
			_ = os.Remove(filepath.Join(dir, ent.Name()))
		}
	}
}

func iconDiskCacheFile(normKey, exePath string) string {
	dir := iconDiskCacheDir()
	if dir == "" || normKey == "" {
		return ""
	}
	var mtime int64
	var fsize int64
	if st, err := os.Stat(exePath); err == nil && !st.IsDir() {
		mtime = st.ModTime().Unix()
		fsize = st.Size()
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s|%d|%d", normKey, mtime, fsize)))
	return filepath.Join(dir, hex.EncodeToString(sum[:14])+".b64")
}

// iconDataURL 返回 exe 图标的 PNG data URL；失败返回空串。
// 结果按归一化路径内存缓存 + 磁盘持久化缓存，重启后无需重新走 GDI 提取。
func iconDataURL(exePath string) string {
	key := normPath(exePath)
	if key == "" {
		return ""
	}
	iconCacheMu.Lock()
	if v, ok := iconCache[key]; ok {
		iconCacheMu.Unlock()
		return v
	}
	iconCacheMu.Unlock()

	diskFile := iconDiskCacheFile(key, exePath)
	if diskFile != "" {
		if st, stErr := os.Stat(diskFile); stErr == nil {
			if raw, err := os.ReadFile(diskFile); err == nil && len(raw) > 0 {
				if time.Since(st.ModTime()) > 7*24*time.Hour {
					now := time.Now()
					_ = os.Chtimes(diskFile, now, now)
				}
				cached := string(raw)
				if cached == "EMPTY" {
					cached = ""
				}
				iconCacheMu.Lock()
				iconCache[key] = cached
				iconCacheMu.Unlock()
				return cached
			}
		}
	}

	url := extractIconPNG(exePath)

	if diskFile != "" {
		toSave := url
		if toSave == "" {
			toSave = "EMPTY"
		}
		_ = os.WriteFile(diskFile, []byte(toSave), 0o644)
	}

	iconCacheMu.Lock()
	iconCache[key] = url
	iconCacheMu.Unlock()
	return url
}

// warmIconDataURLs 并发预热一批 exe 路径的图标缓存（4 协程池），加速全机数百款软件首次扫描。
func warmIconDataURLs(paths []string) {
	if len(paths) == 0 {
		return
	}
	unique := make([]string, 0, len(paths))
	seen := make(map[string]bool, len(paths))
	iconCacheMu.Lock()
	for _, p := range paths {
		k := normPath(p)
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		if _, ok := iconCache[k]; !ok {
			unique = append(unique, p)
		}
	}
	iconCacheMu.Unlock()

	if len(unique) == 0 {
		return
	}
	workers := 4
	if len(unique) < workers {
		workers = len(unique)
	}
	ch := make(chan string, len(unique))
	for _, p := range unique {
		ch <- p
	}
	close(ch)

	var wg sync.WaitGroup
	wg.Add(workers)
	for i := 0; i < workers; i++ {
		go func() {
			defer wg.Done()
			for p := range ch {
				_ = iconDataURL(p)
			}
		}()
	}
	wg.Wait()
}

// extractIconPNG 优先通过 PrivateExtractIconsW 提取 128px/256px 高清原图标，失败回退 SHGetFileInfoW / ExtractIconExW。
func extractIconPNG(exePath string) string {
	p, err := syscall.UTF16PtrFromString(exePath)
	if err != nil {
		return ""
	}

	var img *image.RGBA

	// 1. 首选 PrivateExtractIconsW 直接提取高分原图标（256 -> 128 -> 64 -> 48），避免 SHGetFileInfoW 锁死 32x32 糊图标
	for _, wantSize := range []uintptr{128, 256, 64, 48} {
		var hIcon syscall.Handle
		var iconID uint32
		ret, _, _ := procPrivateExtractIcons.Call(
			uintptr(unsafe.Pointer(p)),
			0,
			wantSize,
			wantSize,
			uintptr(unsafe.Pointer(&hIcon)),
			uintptr(unsafe.Pointer(&iconID)),
			1,
			0,
		)
		if ret != 0 && ret != ^uintptr(0) && hIcon != 0 {
			candidate := hIconToRGBA(hIcon)
			_, _, _ = procDestroyIcon.Call(uintptr(hIcon))
			if candidate != nil {
				img = candidate
				break
			}
		}
	}

	// 2. 回退 SHGetFileInfoW（兼容快捷方式、无内嵌图标资源的壳关联文件）
	if img == nil {
		var shfi shFileInfoW
		ret, _, _ := procSHGetFileInfoW.Call(
			uintptr(unsafe.Pointer(p)),
			0,
			uintptr(unsafe.Pointer(&shfi)),
			unsafe.Sizeof(shfi),
			shgfiIcon|shgfiLargeIcon,
		)
		if ret != 0 && shfi.HIcon != 0 {
			img = hIconToRGBA(shfi.HIcon)
			_, _, _ = procDestroyIcon.Call(uintptr(shfi.HIcon))
		}
	}

	// 3. 兜底 ExtractIconExW
	if img == nil {
		var large, small syscall.Handle
		n, _, _ := procExtractIconExW.Call(
			uintptr(unsafe.Pointer(p)),
			0,
			uintptr(unsafe.Pointer(&large)),
			uintptr(unsafe.Pointer(&small)),
			1,
		)
		if large != 0 {
			if n > 0 {
				img = hIconToRGBA(large)
			}
			_, _, _ = procDestroyIcon.Call(uintptr(large))
		}
		if small != 0 {
			if img == nil {
				img = hIconToRGBA(small)
			}
			_, _, _ = procDestroyIcon.Call(uintptr(small))
		}
	}

	if img == nil {
		return ""
	}

	// 缩放到不超过 128x128（高分屏 2x/3x 下依旧锐利清晰，且按单图标仅上传一次后云端永久缓存）
	img = downscaleRGBA(img, 128)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return ""
	}
	// 极少数极复杂 128x128 图标若体积超 88KB，自动柔和降一档至 96x96
	if buf.Len() > 88*1024 {
		img96 := downscaleRGBA(img, 96)
		buf.Reset()
		if err := png.Encode(&buf, img96); err != nil {
			return ""
		}
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}

func downscaleRGBA(src *image.RGBA, maxDim int) *image.RGBA {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= maxDim && sh <= maxDim {
		return src
	}
	dw, dh := maxDim, maxDim
	if sw > sh && sw > 0 {
		dh = (sh * maxDim) / sw
		if dh < 1 {
			dh = 1
		}
	} else if sh > sw && sh > 0 {
		dw = (sw * maxDim) / sh
		if dw < 1 {
			dw = 1
		}
	}

	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for dy := 0; dy < dh; dy++ {
		sy0 := (dy * sh) / dh
		sy1 := ((dy + 1) * sh) / dh
		if sy1 <= sy0 {
			sy1 = sy0 + 1
		}
		for dx := 0; dx < dw; dx++ {
			sx0 := (dx * sw) / dw
			sx1 := ((dx + 1) * sw) / dw
			if sx1 <= sx0 {
				sx1 = sx0 + 1
			}
			var rSum, gSum, bSum, aSum, cnt int
			for sy := sy0; sy < sy1 && sy < sh; sy++ {
				for sx := sx0; sx < sx1 && sx < sw; sx++ {
					off := src.PixOffset(b.Min.X+sx, b.Min.Y+sy)
					a := int(src.Pix[off+3])
					rSum += int(src.Pix[off]) * a
					gSum += int(src.Pix[off+1]) * a
					bSum += int(src.Pix[off+2]) * a
					aSum += a
					cnt++
				}
			}
			dOff := dst.PixOffset(dx, dy)
			if cnt > 0 && aSum > 0 {
				dst.Pix[dOff] = uint8(rSum / aSum)
				dst.Pix[dOff+1] = uint8(gSum / aSum)
				dst.Pix[dOff+2] = uint8(bSum / aSum)
				dst.Pix[dOff+3] = uint8(aSum / cnt)
			}
		}
	}
	return dst
}

// hIconToRGBA 把 HICON 转成 *image.RGBA。
func hIconToRGBA(h syscall.Handle) *image.RGBA {
	var ii iconInfo
	if ret, _, _ := procGetIconInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&ii))); ret == 0 {
		return nil
	}
	if ii.HbmColor != 0 {
		defer procDeleteObject.Call(uintptr(ii.HbmColor))
	}
	if ii.HbmMask != 0 {
		defer procDeleteObject.Call(uintptr(ii.HbmMask))
	}
	if ii.HbmColor == 0 {
		return nil
	}

	var bm bitmap
	if ret, _, _ := procGetObjectW.Call(
		uintptr(ii.HbmColor),
		unsafe.Sizeof(bm),
		uintptr(unsafe.Pointer(&bm)),
	); ret == 0 {
		return nil
	}
	w, hgt := int(bm.BmWidth), int(bm.BmHeight)
	if w <= 0 || hgt <= 0 || w > 512 || hgt > 512 {
		return nil
	}

	hdc, _, _ := procCreateCompatDC.Call(0)
	if hdc == 0 {
		return nil
	}
	defer procDeleteDC.Call(hdc)

	var bi bitmapInfo
	bi.Header.BiSize = uint32(unsafe.Sizeof(bi.Header))
	bi.Header.BiWidth = int32(w)
	bi.Header.BiHeight = -int32(hgt)
	bi.Header.BiPlanes = 1
	bi.Header.BiBitCount = 32
	bi.Header.BiCompression = 0 // BI_RGB

	buf := make([]byte, w*hgt*4)
	ret, _, _ := procGetDIBits.Call(
		hdc,
		uintptr(ii.HbmColor),
		0,
		uintptr(hgt),
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&bi)),
		0,
	)
	if ret == 0 {
		return nil
	}

	img := image.NewRGBA(image.Rect(0, 0, w, hgt))
	opaque := false
	for y := 0; y < hgt; y++ {
		for x := 0; x < w; x++ {
			i := (y*w + x) * 4
			b, g, r, a := buf[i], buf[i+1], buf[i+2], buf[i+3]
			if a != 0 {
				opaque = true
			}
			o := img.PixOffset(x, y)
			img.Pix[o] = r
			img.Pix[o+1] = g
			img.Pix[o+2] = b
			img.Pix[o+3] = a
		}
	}
	if !opaque {
		// 老式无 Alpha 通道图标：读取 HbmMask 还原真实透明边，避免四角出现纯黑底
		appliedMask := false
		if ii.HbmMask != 0 {
			maskBuf := make([]byte, w*hgt*4)
			var mbi bitmapInfo
			mbi.Header.BiSize = uint32(unsafe.Sizeof(mbi.Header))
			mbi.Header.BiWidth = int32(w)
			mbi.Header.BiHeight = -int32(hgt)
			mbi.Header.BiPlanes = 1
			mbi.Header.BiBitCount = 32
			mbi.Header.BiCompression = 0
			mRet, _, _ := procGetDIBits.Call(
				hdc,
				uintptr(ii.HbmMask),
				0,
				uintptr(hgt),
				uintptr(unsafe.Pointer(&maskBuf[0])),
				uintptr(unsafe.Pointer(&mbi)),
				0,
			)
			if mRet != 0 {
				appliedMask = true
				for y := 0; y < hgt; y++ {
					for x := 0; x < w; x++ {
						i := (y*w + x) * 4
						o := img.PixOffset(x, y)
						// Mask 白色(>=128) 表示透明像素，黑色(<128) 表示不透明像素
						if maskBuf[i] >= 128 && maskBuf[i+1] >= 128 && maskBuf[i+2] >= 128 {
							img.Pix[o] = 0
							img.Pix[o+1] = 0
							img.Pix[o+2] = 0
							img.Pix[o+3] = 0
						} else {
							img.Pix[o+3] = 255
						}
					}
				}
			}
		}
		if !appliedMask {
			for i := 3; i < len(img.Pix); i += 4 {
				img.Pix[i] = 255
			}
		}
	}
	return img
}
