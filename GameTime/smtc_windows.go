//go:build windows

package main

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif"
	"image/jpeg"
	_ "image/png"
	"log"
	"math"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	_ "golang.org/x/image/bmp"
	_ "golang.org/x/image/webp"
)

// ============================================================
// Windows SMTC（系统媒体传输控制）纯 Go 双通道读取器
//   - 音乐通道（NowPlaying）：网易云音乐、QQ音乐、Spotify、Apple Music、Foobar2000 等
//   - 视频通道（NowWatching）：Chrome / Edge / Firefox / Brave 浏览器视频 & PotPlayer / VLC / mpv / B站客户端
//   - 支持读取实时播放时间线（Position/Duration）与等比不裁剪封面缩略图（Thumbnail）
// ============================================================

// NowPlaying 当前 Windows 正在播放的曲目信息。
type NowPlaying struct {
	Title           string  `json:"title"`
	Artist          string  `json:"artist"`
	App             string  `json:"app,omitempty"`
	CoverURL        string  `json:"coverUrl,omitempty"`
	CoverBase64     string  `json:"coverBase64,omitempty"`
	PositionSeconds int64   `json:"positionSeconds,omitempty"`
	DurationSeconds int64   `json:"durationSeconds,omitempty"`
	PlaybackRate    float64 `json:"playbackRate,omitempty"`
}

// NowWatching 当前浏览器或本地播放器正在播放的视频信息。
type NowWatching struct {
	Title           string  `json:"title"`
	Artist          string  `json:"artist,omitempty"`
	Site            string  `json:"site,omitempty"`
	App             string  `json:"app,omitempty"`
	CoverURL        string  `json:"coverUrl,omitempty"`
	CoverBase64     string  `json:"coverBase64,omitempty"`
	Source          string  `json:"source,omitempty"` // "extension" | "smtc"
	KnownSite       bool    `json:"known_site,omitempty"`
	WatchSeconds    int64   `json:"watch_seconds,omitempty"`
	PositionSeconds int64   `json:"positionSeconds,omitempty"`
	DurationSeconds int64   `json:"durationSeconds,omitempty"`
	PlaybackRate    float64 `json:"playbackRate,omitempty"`
	ProgressPercent int     `json:"progress_percent,omitempty"`
}

var (
	combaseDLL                    = syscall.NewLazyDLL("combase.dll")
	procRoInitialize              = combaseDLL.NewProc("RoInitialize")
	procRoUninitialize            = combaseDLL.NewProc("RoUninitialize")
	procRoGetActivationFactory    = combaseDLL.NewProc("RoGetActivationFactory")
	procWindowsCreateString       = combaseDLL.NewProc("WindowsCreateString")
	procWindowsDeleteString       = combaseDLL.NewProc("WindowsDeleteString")
	procWindowsGetStringRawBuffer = combaseDLL.NewProc("WindowsGetStringRawBuffer")
)

const (
	roInitMultithreaded  = 1
	asyncStatusStarted   = 0
	asyncStatusCompleted = 1
	playbackStatusPlaying = 4
)

var (
	iidSMTCManagerStatics = comGUID{
		0x2050c4ee, 0x11a0, 0x57de,
		[8]byte{0xae, 0xd7, 0xc9, 0x7c, 0x70, 0x33, 0x82, 0x45},
	}
	iidIAsyncInfo = comGUID{
		0x00000036, 0x0000, 0x0000,
		[8]byte{0xc0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x46},
	}
	iidIRandomAccessStream = comGUID{
		0x905a0fe1, 0xbc53, 0x11df,
		[8]byte{0x8c, 0x49, 0x00, 0x1e, 0x4f, 0xc6, 0x86, 0xda},
	}
	iidIInputStream = comGUID{
		0x905a0fe2, 0xbc53, 0x11df,
		[8]byte{0x8c, 0x49, 0x00, 0x1e, 0x4f, 0xc6, 0x86, 0xda},
	}
	iidIBufferFactory = comGUID{
		0x71af914d, 0xc10f, 0x484b,
		[8]byte{0xbc, 0x50, 0x14, 0xbc, 0x62, 0x3b, 0x3a, 0x27},
	}
	iidIBufferByteAccess = comGUID{
		0x905a0fef, 0xbc53, 0x11df,
		[8]byte{0x8c, 0x49, 0x00, 0x1e, 0x4f, 0xc6, 0x86, 0xda},
	}
)

const (
	smtcManagerClassName = "Windows.Media.Control.GlobalSystemMediaTransportControlsSessionManager"
	winrtBufferClassName = "Windows.Storage.Streams.Buffer"
	smtcArtMaxLongEdge   = 240
)

var (
	smtcArtCacheMu    sync.Mutex
	smtcArtCacheKey   string
	smtcArtCacheValue string
)

type rawSMTCItem struct {
	appID           string
	appLabel        string
	title           string
	artist          string
	coverBase64     string
	positionSeconds int64
	durationSeconds int64
	progressPercent int
	isBrowser       bool
	isVideo         bool
}

// readNowPlayingSMTC 兼容旧签名（仅取音乐）。
func readNowPlayingSMTC(ignoreBrowser bool) (*NowPlaying, error) {
	music, _, err := readMediaStateSMTC(true, ignoreBrowser, false)
	return music, err
}

// readMediaStateSMTC 一次扫描 SMTC 会话，同时分离出「正在听的音乐」与「正在看的视频」。
func readMediaStateSMTC(wantMusic, ignoreBrowserMusic, wantVideo bool) (*NowPlaying, *NowWatching, error) {
	if !wantMusic && !wantVideo {
		return nil, nil, nil
	}

	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hr, _, _ := procRoInitialize.Call(roInitMultithreaded)
	if int32(hr) >= 0 {
		defer procRoUninitialize.Call()
	}

	hClass, err := winrtCreateString(smtcManagerClassName)
	if err != nil {
		return nil, nil, err
	}
	defer winrtDeleteString(hClass)

	var factory unsafe.Pointer
	r, _, _ := procRoGetActivationFactory.Call(
		hClass,
		uintptr(unsafe.Pointer(&iidSMTCManagerStatics)),
		uintptr(unsafe.Pointer(&factory)),
	)
	if int32(r) < 0 || factory == nil {
		return nil, nil, fmt.Errorf("RoGetActivationFactory 失败 hr=0x%08X", uint32(r))
	}
	defer comRelease(factory)

	var op unsafe.Pointer
	if _, err := comVtbl(factory, 6, uintptr(unsafe.Pointer(&op))); err != nil || op == nil {
		return nil, nil, fmt.Errorf("RequestAsync 失败: %w", err)
	}
	defer comRelease(op)

	mgr, err := winrtAwaitAsyncOp(op, 1500*time.Millisecond)
	if err != nil || mgr == nil {
		return nil, nil, err
	}
	defer comRelease(mgr)

	var items []rawSMTCItem

	// 1. 当前焦点会话优先排第一
	var curSess unsafe.Pointer
	if _, err := comVtbl(mgr, 6, uintptr(unsafe.Pointer(&curSess))); err == nil && curSess != nil {
		if it := extractSMTCItem(curSess); it != nil {
			items = append(items, *it)
		}
		comRelease(curSess)
	}

	// 2. 遍历全部播放中的会话
	var list unsafe.Pointer
	if _, err := comVtbl(mgr, 7, uintptr(unsafe.Pointer(&list))); err == nil && list != nil {
		var size uint32
		if _, err := comVtbl(list, 7, uintptr(unsafe.Pointer(&size))); err == nil && size > 0 {
			if size > 32 {
				size = 32
			}
			for i := uint32(0); i < size; i++ {
				var sess unsafe.Pointer
				if _, err := comVtbl(list, 6, uintptr(i), uintptr(unsafe.Pointer(&sess))); err != nil || sess == nil {
					continue
				}
				it := extractSMTCItem(sess)
				comRelease(sess)
				if it != nil && !containsSMTCItem(items, *it) {
					items = append(items, *it)
				}
			}
		}
		comRelease(list)
	}

	if len(items) == 0 {
		return nil, nil, nil
	}

	var browserTitles []string
	if wantVideo {
		for _, it := range items {
			if it.isBrowser {
				browserTitles = collectBrowserWindowTitles()
				break
			}
		}
	}

	var music *NowPlaying
	var video *NowWatching

	for _, it := range items {
		if it.isBrowser {
			site, cleanTitle, isWebMusic, knownSite := classifyBrowserMedia(it.title, it.artist, browserTitles)
			if isWebMusic {
				if wantMusic && !ignoreBrowserMusic && music == nil {
					music = &NowPlaying{
						Title:           cleanTitle,
						Artist:          it.artist,
						App:             site,
						CoverBase64:     it.coverBase64,
						PositionSeconds: it.positionSeconds,
						DurationSeconds: it.durationSeconds,
						PlaybackRate:    1,
					}
				}
				continue
			}
			if wantVideo && video == nil {
				video = &NowWatching{
					Title:           cleanTitle,
					Artist:          it.artist,
					Site:            site,
					App:             it.appLabel,
					CoverBase64:     it.coverBase64,
					Source:          "smtc",
					KnownSite:       knownSite,
					PositionSeconds: it.positionSeconds,
					DurationSeconds: it.durationSeconds,
					PlaybackRate:    1,
					ProgressPercent: it.progressPercent,
				}
			}
			if wantMusic && !ignoreBrowserMusic && music == nil {
				music = &NowPlaying{
					Title:           cleanTitle,
					Artist:          it.artist,
					App:             it.appLabel,
					CoverBase64:     it.coverBase64,
					PositionSeconds: it.positionSeconds,
					DurationSeconds: it.durationSeconds,
					PlaybackRate:    1,
				}
			}
			continue
		}

		if it.isVideo {
			if wantVideo && video == nil {
				video = &NowWatching{
					Title:           it.title,
					Artist:          it.artist,
					Site:            it.appLabel,
					App:             it.appLabel,
					CoverBase64:     it.coverBase64,
					Source:          "smtc",
					KnownSite:       true,
					PositionSeconds: it.positionSeconds,
					DurationSeconds: it.durationSeconds,
					PlaybackRate:    1,
					ProgressPercent: it.progressPercent,
				}
			}
			continue
		}

		if wantMusic && music == nil {
			music = &NowPlaying{
				Title:           it.title,
				Artist:          it.artist,
				App:             it.appLabel,
				CoverBase64:     it.coverBase64,
				PositionSeconds: it.positionSeconds,
				DurationSeconds: it.durationSeconds,
				PlaybackRate:    1,
			}
		}
	}

	return music, video, nil
}

func containsSMTCItem(list []rawSMTCItem, cand rawSMTCItem) bool {
	for _, x := range list {
		if x.appID == cand.appID && x.title == cand.title {
			return true
		}
	}
	return false
}

func extractSMTCItem(sess unsafe.Pointer) *rawSMTCItem {
	var pbInfo unsafe.Pointer
	if _, err := comVtbl(sess, 9, uintptr(unsafe.Pointer(&pbInfo))); err != nil || pbInfo == nil {
		return nil
	}
	var status int32
	_, err := comVtbl(pbInfo, 7, uintptr(unsafe.Pointer(&status)))
	comRelease(pbInfo)
	if err != nil || status != playbackStatusPlaying {
		return nil
	}

	var hApp uintptr
	appID := ""
	if _, err := comVtbl(sess, 6, uintptr(unsafe.Pointer(&hApp))); err == nil && hApp != 0 {
		appID = winrtReadString(hApp)
		winrtDeleteString(hApp)
	}

	var propsOp unsafe.Pointer
	if _, err := comVtbl(sess, 7, uintptr(unsafe.Pointer(&propsOp))); err != nil || propsOp == nil {
		return nil
	}
	defer comRelease(propsOp)

	props, err := winrtAwaitAsyncOp(propsOp, 1500*time.Millisecond)
	if err != nil || props == nil {
		return nil
	}
	defer comRelease(props)

	title := strings.TrimSpace(readWinRTPropString(props, 6))
	artist := strings.TrimSpace(readWinRTPropString(props, 9))
	if artist == "" {
		artist = strings.TrimSpace(readWinRTPropString(props, 8))
	}
	if title == "" {
		return nil
	}

	posSec, durSec, progPct := extractSMTCTimeline(sess)
	artKey := appID + "|" + title + "|" + artist
	coverB64 := extractSMTCThumbnailCached(props, artKey)

	return &rawSMTCItem{
		appID:           appID,
		appLabel:        friendlyMediaAppName(appID),
		title:           title,
		artist:          artist,
		coverBase64:     coverB64,
		positionSeconds: posSec,
		durationSeconds: durSec,
		progressPercent: progPct,
		isBrowser:       isBrowserMediaApp(appID),
		isVideo:         isDedicatedVideoApp(appID),
	}
}

// extractSMTCTimeline 读取 SMTC 实时播放时间线（GetTimelineProperties -> StartTime/EndTime/Position/LastUpdatedTime）。
func extractSMTCTimeline(sess unsafe.Pointer) (posSec int64, durSec int64, progPct int) {
	var tl unsafe.Pointer
	if _, err := comVtbl(sess, 8, uintptr(unsafe.Pointer(&tl))); err != nil || tl == nil {
		return 0, 0, 0
	}
	defer comRelease(tl)

	var startTicks, endTicks, posTicks, lastUpdTicks int64
	_, _ = comVtbl(tl, 6, uintptr(unsafe.Pointer(&startTicks)))
	_, _ = comVtbl(tl, 7, uintptr(unsafe.Pointer(&endTicks)))
	_, _ = comVtbl(tl, 10, uintptr(unsafe.Pointer(&posTicks)))
	_, _ = comVtbl(tl, 11, uintptr(unsafe.Pointer(&lastUpdTicks)))

	if endTicks <= startTicks {
		return 0, 0, 0
	}
	durSec = (endTicks - startTicks) / 10_000_000
	if durSec <= 0 || durSec > 24*3600 {
		return 0, 0, 0
	}
	posSec = (posTicks - startTicks) / 10_000_000
	if posSec < 0 {
		posSec = 0
	}
	// WinRT DateTime 起点为 1601-01-01 UTC（与 Unix 纪元差 11644473600 秒）
	if lastUpdTicks > 116444736000000000 {
		updUnix := (lastUpdTicks - 116444736000000000) / 10_000_000
		delta := time.Now().Unix() - updUnix
		if delta > 0 && delta < 3600 {
			posSec += delta
		}
	}
	if posSec > durSec {
		posSec = durSec
	}
	progPct = int(math.Round(float64(posSec) * 100.0 / float64(durSec)))
	if progPct < 0 {
		progPct = 0
	}
	if progPct > 100 {
		progPct = 100
	}
	return posSec, durSec, progPct
}

// extractSMTCThumbnailCached 从 MediaProperties.Thumbnail 读取原图并等比不裁剪缩放（长边 <= 240px），同曲目复用缓存。
func extractSMTCThumbnailCached(props unsafe.Pointer, artKey string) string {
	smtcArtCacheMu.Lock()
	if artKey == smtcArtCacheKey && smtcArtCacheValue != "" {
		v := smtcArtCacheValue
		smtcArtCacheMu.Unlock()
		return v
	}
	smtcArtCacheMu.Unlock()

	var thumbRef unsafe.Pointer
	if _, err := comVtbl(props, 15, uintptr(unsafe.Pointer(&thumbRef))); err != nil || thumbRef == nil {
		return ""
	}
	defer comRelease(thumbRef)

	var openOp unsafe.Pointer
	if _, err := comVtbl(thumbRef, 6, uintptr(unsafe.Pointer(&openOp))); err != nil || openOp == nil {
		return ""
	}
	defer comRelease(openOp)

	stream, err := winrtAwaitAsyncOp(openOp, 1200*time.Millisecond)
	if err != nil || stream == nil {
		return ""
	}
	defer comRelease(stream)

	rawBytes := readWinRTRandomAccessStream(stream, 2*1024*1024)
	if len(rawBytes) < 32 {
		log.Printf("[smtc] 缩略图读取为空 key=%s bytes=%d", artKey, len(rawBytes))
		return ""
	}
	b64 := encodeProportionalJPEG(rawBytes, smtcArtMaxLongEdge)
	if b64 == "" {
		// 若格式已是标准 JPEG/PNG/WebP 且体积不大，直接透传兜底
		if len(rawBytes) <= 96*1024 && isSupportedRawImage(rawBytes) {
			b64 = base64.StdEncoding.EncodeToString(rawBytes)
		} else {
			log.Printf("[smtc] 缩略图解码失败 key=%s bytes=%d head=%x", artKey, len(rawBytes), rawBytes[:minInt(12, len(rawBytes))])
		}
	}
	if b64 != "" {
		smtcArtCacheMu.Lock()
		smtcArtCacheKey = artKey
		smtcArtCacheValue = b64
		smtcArtCacheMu.Unlock()
	}
	return b64
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func isSupportedRawImage(buf []byte) bool {
	if len(buf) < 12 {
		return false
	}
	if buf[0] == 0xff && buf[1] == 0xd8 && buf[2] == 0xff {
		return true
	}
	if buf[0] == 0x89 && buf[1] == 0x50 && buf[2] == 0x4e && buf[3] == 0x47 {
		return true
	}
	if string(buf[0:4]) == "RIFF" && string(buf[8:12]) == "WEBP" {
		return true
	}
	return false
}

func readWinRTRandomAccessStream(stream unsafe.Pointer, maxBytes uint64) []byte {
	var ras unsafe.Pointer
	if _, err := comVtbl(stream, 0,
		uintptr(unsafe.Pointer(&iidIRandomAccessStream)),
		uintptr(unsafe.Pointer(&ras)),
	); err != nil || ras == nil {
		return nil
	}
	defer comRelease(ras)

	// 先归零流指针（IRandomAccessStream.Seek = vtable 11）
	_, _ = comVtbl(ras, 11, 0)

	var size uint64
	if _, err := comVtbl(ras, 6, uintptr(unsafe.Pointer(&size))); err != nil || size > maxBytes {
		size = 0
	}

	var inp unsafe.Pointer
	if _, err := comVtbl(stream, 0,
		uintptr(unsafe.Pointer(&iidIInputStream)),
		uintptr(unsafe.Pointer(&inp)),
	); err != nil || inp == nil {
		return nil
	}
	defer comRelease(inp)

	hBufClass, err := winrtCreateString(winrtBufferClassName)
	if err != nil {
		return nil
	}
	defer winrtDeleteString(hBufClass)

	var bufFactory unsafe.Pointer
	r, _, _ := procRoGetActivationFactory.Call(
		hBufClass,
		uintptr(unsafe.Pointer(&iidIBufferFactory)),
		uintptr(unsafe.Pointer(&bufFactory)),
	)
	if int32(r) < 0 || bufFactory == nil {
		return nil
	}
	defer comRelease(bufFactory)

	chunkCap := uint32(65536)
	if size > 0 && size < uint64(chunkCap) {
		chunkCap = uint32(size)
	}
	var out []byte
	if size > 0 {
		out = make([]byte, 0, size)
	}

	for uint64(len(out)) < maxBytes {
		toRead := chunkCap
		if size > 0 {
			rem := size - uint64(len(out))
			if rem == 0 {
				break
			}
			if rem < uint64(toRead) {
				toRead = uint32(rem)
			}
		}

		var ibuf unsafe.Pointer
		if _, err := comVtbl(bufFactory, 6, uintptr(toRead), uintptr(unsafe.Pointer(&ibuf))); err != nil || ibuf == nil {
			break
		}

		var readOp unsafe.Pointer
		_, err := comVtbl(inp, 6,
			uintptr(ibuf),
			uintptr(toRead),
			0,
			uintptr(unsafe.Pointer(&readOp)),
		)
		comRelease(ibuf)
		if err != nil || readOp == nil {
			break
		}

		resBuf, err := winrtAwaitAsyncOpWithProgress(readOp, 1200*time.Millisecond)
		comRelease(readOp)
		if err != nil || resBuf == nil {
			break
		}

		var length uint32
		_, lenErr := comVtbl(resBuf, 7, uintptr(unsafe.Pointer(&length)))
		if lenErr != nil || length == 0 || uint64(length) > maxBytes {
			comRelease(resBuf)
			break
		}

		var byteAccess unsafe.Pointer
		_, qiErr := comVtbl(resBuf, 0,
			uintptr(unsafe.Pointer(&iidIBufferByteAccess)),
			uintptr(unsafe.Pointer(&byteAccess)),
		)
		if qiErr != nil || byteAccess == nil {
			comRelease(resBuf)
			break
		}

		var dataPtr uintptr
		_, ptrErr := comVtbl(byteAccess, 3, uintptr(unsafe.Pointer(&dataPtr)))
		if ptrErr == nil && dataPtr != 0 {
			src := unsafe.Slice((*byte)(unsafe.Pointer(dataPtr)), length)
			out = append(out, src...)
		}
		comRelease(byteAccess)
		comRelease(resBuf)
		if ptrErr != nil || dataPtr == 0 {
			break
		}
	}
	return out
}

// encodeProportionalJPEG 按原图真实比例缩放（绝不裁剪），长边 <= maxLongEdge，输出轻量 JPEG Base64。
func encodeProportionalJPEG(raw []byte, maxLongEdge int) string {
	img, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil || img == nil {
		return ""
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 4 || h <= 4 {
		return ""
	}
	target := img
	longEdge := w
	if h > longEdge {
		longEdge = h
	}
	if longEdge > maxLongEdge {
		scale := float64(maxLongEdge) / float64(longEdge)
		nw := int(math.Round(float64(w) * scale))
		nh := int(math.Round(float64(h) * scale))
		if nw < 1 {
			nw = 1
		}
		if nh < 1 {
			nh = 1
		}
		dst := image.NewRGBA(image.Rect(0, 0, nw, nh))
		for y := 0; y < nh; y++ {
			sy := b.Min.Y + int(float64(y)*float64(h)/float64(nh))
			if sy >= b.Max.Y {
				sy = b.Max.Y - 1
			}
			for x := 0; x < nw; x++ {
				sx := b.Min.X + int(float64(x)*float64(w)/float64(nw))
				if sx >= b.Max.X {
					sx = b.Max.X - 1
				}
				dst.Set(x, y, img.At(sx, sy))
			}
		}
		target = dst
	}
	var out bytes.Buffer
	if err := jpeg.Encode(&out, target, &jpeg.Options{Quality: 78}); err != nil {
		return ""
	}
	if out.Len() < 32 || out.Len() > 96*1024 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(out.Bytes())
}

func readWinRTPropString(obj unsafe.Pointer, vtblIndex int) string {
	var hs uintptr
	if _, err := comVtbl(obj, vtblIndex, uintptr(unsafe.Pointer(&hs))); err != nil || hs == 0 {
		return ""
	}
	defer winrtDeleteString(hs)
	return winrtReadString(hs)
}

func winrtAwaitAsyncOp(op unsafe.Pointer, timeout time.Duration) (unsafe.Pointer, error) {
	return winrtAwaitAsyncResult(op, 8, timeout)
}

func winrtAwaitAsyncOpWithProgress(op unsafe.Pointer, timeout time.Duration) (unsafe.Pointer, error) {
	return winrtAwaitAsyncResult(op, 10, timeout)
}

func winrtAwaitAsyncResult(op unsafe.Pointer, getResultsVtblIdx int, timeout time.Duration) (unsafe.Pointer, error) {
	var asyncInfo unsafe.Pointer
	if _, err := comVtbl(op, 0,
		uintptr(unsafe.Pointer(&iidIAsyncInfo)),
		uintptr(unsafe.Pointer(&asyncInfo)),
	); err != nil || asyncInfo == nil {
		return nil, fmt.Errorf("QueryInterface(IAsyncInfo) 失败: %w", err)
	}
	defer comRelease(asyncInfo)

	deadline := time.Now().Add(timeout)
	for {
		var st int32
		if _, err := comVtbl(asyncInfo, 7, uintptr(unsafe.Pointer(&st))); err != nil {
			return nil, err
		}
		if st == asyncStatusCompleted {
			break
		}
		if st != asyncStatusStarted {
			return nil, fmt.Errorf("WinRT 异步操作未完成 status=%d", st)
		}
		if time.Now().After(deadline) {
			_, _ = comVtbl(asyncInfo, 9)
			return nil, fmt.Errorf("WinRT 异步操作超时")
		}
		time.Sleep(5 * time.Millisecond)
	}

	var result unsafe.Pointer
	if _, err := comVtbl(op, getResultsVtblIdx, uintptr(unsafe.Pointer(&result))); err != nil {
		return nil, err
	}
	return result, nil
}

func winrtCreateString(s string) (uintptr, error) {
	u16, err := syscall.UTF16FromString(s)
	if err != nil {
		return 0, err
	}
	var hs uintptr
	r, _, _ := procWindowsCreateString.Call(
		uintptr(unsafe.Pointer(&u16[0])),
		uintptr(len(u16)-1),
		uintptr(unsafe.Pointer(&hs)),
	)
	if int32(r) < 0 {
		return 0, fmt.Errorf("WindowsCreateString 失败 hr=0x%08X", uint32(r))
	}
	return hs, nil
}

func winrtDeleteString(hs uintptr) {
	if hs != 0 {
		_, _, _ = procWindowsDeleteString.Call(hs)
	}
}

func winrtReadString(hs uintptr) string {
	if hs == 0 {
		return ""
	}
	var length uint32
	ptr, _, _ := procWindowsGetStringRawBuffer.Call(hs, uintptr(unsafe.Pointer(&length)))
	if ptr == 0 || length == 0 {
		return ""
	}
	buf := unsafe.Slice((*uint16)(unsafe.Pointer(ptr)), length)
	return syscall.UTF16ToString(buf)
}

func isBrowserMediaApp(appID string) bool {
	low := strings.ToLower(appID)
	browsers := []string{
		"chrome",
		"msedge",
		"microsoftedge",
		"firefox",
		"brave",
		"opera",
		"vivaldi",
		"arc.exe",
		"qqbrowser",
		"360se",
		"360chrome",
		"centbrowser",
		"floorp",
		"zen.exe",
	}
	for _, b := range browsers {
		if strings.Contains(low, b) {
			return true
		}
	}
	return false
}

func isDedicatedVideoApp(appID string) bool {
	low := strings.ToLower(appID)
	videoApps := []string{
		"potplayer",
		"vlc",
		"mpv",
		"mpc-hc",
		"mpc-be",
		"bilibili",
		"bili",
		"qqlive",
		"iqiyi",
		"youku",
		"kodi",
		"jellyfin",
		"emby",
		"microsoft.zunevideo",
	}
	for _, v := range videoApps {
		if strings.Contains(low, v) {
			return true
		}
	}
	return false
}

func friendlyMediaAppName(appID string) string {
	raw := strings.TrimSpace(appID)
	if raw == "" {
		return ""
	}
	low := strings.ToLower(raw)
	switch {
	case strings.Contains(low, "cloudmusic"):
		return "网易云音乐"
	case strings.Contains(low, "qqmusic"):
		return "QQ 音乐"
	case strings.Contains(low, "spotify"):
		return "Spotify"
	case strings.Contains(low, "applemusic") || strings.Contains(low, "itunes"):
		return "Apple Music"
	case strings.Contains(low, "foobar2000"):
		return "Foobar2000"
	case strings.Contains(low, "kugou"):
		return "酷狗音乐"
	case strings.Contains(low, "kuwo"):
		return "酷我音乐"
	case strings.Contains(low, "lx-music") || strings.Contains(low, "lxmusic"):
		return "洛雪音乐"
	case strings.Contains(low, "yesplaymusic"):
		return "YesPlayMusic"
	case strings.Contains(low, "musicbee"):
		return "MusicBee"
	case strings.Contains(low, "aimp"):
		return "AIMP"
	case strings.Contains(low, "potplayer"):
		return "PotPlayer"
	case strings.Contains(low, "bilibili") || strings.Contains(low, "danmaku"):
		return "哔哩哔哩"
	case strings.Contains(low, "qqlive"):
		return "腾讯视频"
	case strings.Contains(low, "iqiyi"):
		return "爱奇艺"
	case strings.Contains(low, "mpv"):
		return "mpv"
	case strings.Contains(low, "zunemusic"):
		return "Windows 媒体播放器"
	case strings.Contains(low, "zunevideo"):
		return "电影和电视"
	case strings.Contains(low, "vlc"):
		return "VLC"
	case strings.Contains(low, "msedge") || strings.Contains(low, "microsoftedge"):
		return "Edge"
	case strings.Contains(low, "chrome"):
		return "Chrome"
	case strings.Contains(low, "firefox"):
		return "Firefox"
	case strings.Contains(low, "brave"):
		return "Brave"
	}

	if idx := strings.IndexByte(raw, '!'); idx > 0 {
		raw = raw[:idx]
	}
	base := filepath.Base(raw)
	base = strings.TrimSuffix(base, ".exe")
	base = strings.TrimSuffix(base, ".EXE")
	if idx := strings.IndexByte(base, '_'); idx > 0 {
		base = base[:idx]
	}
	return base
}
