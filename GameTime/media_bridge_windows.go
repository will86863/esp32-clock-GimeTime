//go:build windows

package main

import (
	"encoding/json"
	"log"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 浏览器视频识别与本地插件桥接器（双引擎）
//
// 引擎 1（免插件开箱即用）：
//   Windows SMTC 读取到 Chrome/Edge/Firefox 正在播放音视频时，结合浏览器窗口标题后缀
//   自动识别 B站 / YouTube / Twitch / AcFun / NicoNico / Netflix / 爱奇艺 / 腾讯视频 等平台。
//
// 引擎 2（配套浏览器插件增强，127.0.0.1:17580）：
//   接收 GameTime Media Bridge 浏览器扩展推送的精确站点、干净视频标题、UP主与播放进度百分比，
//   且天然受扩展内「允许同步的视频网站域名白名单」保护，后台切标签页同样 100% 精准。
// ============================================================

const browserBridgeAddr = "127.0.0.1:17580"

type browserExtensionPayload struct {
	Playing      bool    `json:"playing"`
	Site         string  `json:"site"`
	Domain       string  `json:"domain"`
	Title        string  `json:"title"`
	Author       string  `json:"author"`
	CoverURL     string  `json:"coverUrl"`
	Browser      string  `json:"browser"`
	CurrentTime  float64 `json:"currentTime"`
	Duration     float64 `json:"duration"`
	PlaybackRate float64 `json:"playbackRate"`
}

var (
	extMediaMu      sync.RWMutex
	latestExtMedia  *NowWatching
	latestExtAt     time.Time
	bridgeStarted   bool
	bridgeStartLock sync.Mutex
)

// startBrowserMediaBridge 启动仅绑定本机回环 127.0.0.1:17580 的扩展接收服务。
func startBrowserMediaBridge() {
	bridgeStartLock.Lock()
	if bridgeStarted {
		bridgeStartLock.Unlock()
		return
	}
	bridgeStarted = true
	bridgeStartLock.Unlock()

	ln, err := net.Listen("tcp", browserBridgeAddr)
	if err != nil {
		log.Printf("[media-bridge] 端口 %s 已被占用或不可用: %v", browserBridgeAddr, err)
		return
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/api/ping", func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedBridgeOrigin(r) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		setBridgeCORS(w, r)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true,"app":"GameTime","version":"` + appVersion + `"}`))
	})

	mux.HandleFunc("/api/browser-media", func(w http.ResponseWriter, r *http.Request) {
		if !isAllowedBridgeOrigin(r) {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		setBridgeCORS(w, r)
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var p browserExtensionPayload
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16*1024))
		if err := dec.Decode(&p); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}

		extMediaMu.Lock()
		if !p.Playing || strings.TrimSpace(p.Title) == "" {
			latestExtMedia = nil
			latestExtAt = time.Now()
		} else {
			prog := 0
			if p.Duration > 1 && p.CurrentTime >= 0 {
				prog = int((p.CurrentTime / p.Duration) * 100)
				if prog > 100 {
					prog = 100
				}
			}
			site := strings.TrimSpace(p.Site)
			if site == "" {
				site = siteLabelFromDomain(p.Domain)
			}
			rate := p.PlaybackRate
			if rate <= 0.1 || rate > 4 {
				rate = 1
			}
			posSec := int64(-1)
			if p.CurrentTime >= 0 {
				posSec = int64(p.CurrentTime)
			}
			durSec := int64(0)
			if p.Duration > 1 {
				durSec = int64(p.Duration)
			}
			latestExtMedia = &NowWatching{
				Title:           cleanBrowserVideoTitle(p.Title),
				Artist:          strings.TrimSpace(p.Author),
				Site:            site,
				App:             strings.TrimSpace(p.Browser),
				CoverURL:        strings.TrimSpace(p.CoverURL),
				Source:          "extension",
				KnownSite:       true,
				PositionSeconds: posSec,
				DurationSeconds: durSec,
				PlaybackRate:    rate,
				ProgressPercent: prog,
			}
			latestExtAt = time.Now()
		}
		extMediaMu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	})

	srv := &http.Server{
		Handler:      mux,
		ReadTimeout:  3 * time.Second,
		WriteTimeout: 3 * time.Second,
	}
	go func() {
		log.Printf("[media-bridge] 浏览器视频扩展桥接监听于 http://%s", browserBridgeAddr)
		_ = srv.Serve(ln)
	}()
}

// isAllowedBridgeOrigin 仅放行浏览器扩展上下文（chrome-extension:// / moz-extension://）或无 Origin 的本机进程，
// 拒绝任何普通 http(s):// 网页通过跨站请求伪造视频播放状态。
func isAllowedBridgeOrigin(r *http.Request) bool {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin == "" {
		return true
	}
	low := strings.ToLower(origin)
	return strings.HasPrefix(low, "chrome-extension://") ||
		strings.HasPrefix(low, "moz-extension://") ||
		strings.HasPrefix(low, "safari-web-extension://")
}

func setBridgeCORS(w http.ResponseWriter, r *http.Request) {
	origin := strings.TrimSpace(r.Header.Get("Origin"))
	if origin != "" && isAllowedBridgeOrigin(r) {
		w.Header().Set("Access-Control-Allow-Origin", origin)
		w.Header().Set("Vary", "Origin")
		w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, X-GameTime-Bridge")
		w.Header().Set("Access-Control-Allow-Private-Network", "true")
	}
}

// resolveActiveWatching 优先采用配套浏览器扩展的精准上报（15s 内新鲜），未装扩展时无缝回退 Windows SMTC。
func resolveActiveWatching(smtcVideo *NowWatching) *NowWatching {
	extMediaMu.RLock()
	ext := latestExtMedia
	at := latestExtAt
	extMediaMu.RUnlock()

	if ext != nil && time.Since(at) <= 15*time.Second {
		cp := *ext
		if cp.CoverURL == "" && cp.CoverBase64 == "" && smtcVideo != nil && smtcVideo.CoverBase64 != "" {
			cp.CoverBase64 = smtcVideo.CoverBase64
		}
		return &cp
	}
	return smtcVideo
}

// ExtensionBridgeConnected 返回最近 30 秒内是否收到过浏览器插件的活跃通讯。
func ExtensionBridgeConnected() bool {
	extMediaMu.RLock()
	defer extMediaMu.RUnlock()
	return !latestExtAt.IsZero() && time.Since(latestExtAt) <= 30*time.Second
}

func siteLabelFromDomain(domain string) string {
	d := strings.ToLower(strings.TrimSpace(domain))
	switch {
	case strings.Contains(d, "bilibili.com"):
		return "哔哩哔哩"
	case strings.Contains(d, "youtube.com") || strings.Contains(d, "youtu.be"):
		return "YouTube"
	case strings.Contains(d, "twitch.tv"):
		return "Twitch"
	case strings.Contains(d, "acfun.cn"):
		return "AcFun"
	case strings.Contains(d, "nicovideo.jp"):
		return "ニコニコ動画"
	case strings.Contains(d, "netflix.com"):
		return "Netflix"
	case strings.Contains(d, "disneyplus.com"):
		return "Disney+"
	case strings.Contains(d, "iqiyi.com"):
		return "爱奇艺"
	case strings.Contains(d, "v.qq.com"):
		return "腾讯视频"
	case strings.Contains(d, "youku.com"):
		return "优酷"
	case strings.Contains(d, "douyin.com"):
		return "抖音"
	case strings.Contains(d, "tiktok.com"):
		return "TikTok"
	default:
		if d != "" {
			return d
		}
		return "浏览器视频"
	}
}

var browserWinSuffixes = []string{
	" - Google Chrome",
	" - Microsoft​ Edge",
	" - Microsoft Edge",
	" — Mozilla Firefox",
	" - Mozilla Firefox",
	" - Brave",
	" - Vivaldi",
	" - Arc",
}

func collectBrowserWindowTitles() []string {
	wins := listVisibleWindows()
	var out []string
	for _, w := range wins {
		for _, suf := range browserWinSuffixes {
			if strings.Contains(w.title, suf) || strings.HasSuffix(w.title, "Chrome") || strings.HasSuffix(w.title, "Edge") || strings.HasSuffix(w.title, "Firefox") {
				out = append(out, w.title)
				break
			}
		}
	}
	return out
}

type siteRule struct {
	keywords []string
	label    string
	isMusic  bool
}

var knownBrowserSiteRules = []siteRule{
	{keywords: []string{"youtube music"}, label: "YouTube Music", isMusic: true},
	{keywords: []string{"网易云音乐"}, label: "网易云音乐网页版", isMusic: true},
	{keywords: []string{"qq音乐", "y.qq.com"}, label: "QQ 音乐网页版", isMusic: true},
	{keywords: []string{"_哔哩哔哩_bilibili", "- 哔哩哔哩", "哔哩哔哩 (゜-゜)つロ", "_bilibili", "番剧 - 哔哩哔哩"}, label: "哔哩哔哩"},
	{keywords: []string{"- youtube", "| youtube"}, label: "YouTube"},
	{keywords: []string{"- twitch", "twitch"}, label: "Twitch"},
	{keywords: []string{"- acfun", "acfun弹幕视频网"}, label: "AcFun"},
	{keywords: []string{"ニコニコ動画", "nicovideo"}, label: "ニコニコ動画"},
	{keywords: []string{"netflix"}, label: "Netflix"},
	{keywords: []string{"disney+"}, label: "Disney+"},
	{keywords: []string{"- 爱奇艺", "iqiyi"}, label: "爱奇艺"},
	{keywords: []string{"- 腾讯视频"}, label: "腾讯视频"},
	{keywords: []string{"- 优酷视频", "优酷"}, label: "优酷"},
	{keywords: []string{"- 抖音"}, label: "抖音"},
}

// classifyBrowserMedia 从 SMTC 标题 + 浏览器窗口标题推断视频平台并清理多余后缀。
func classifyBrowserMedia(smtcTitle, smtcArtist string, winTitles []string) (site string, cleanTitle string, isWebMusic bool, knownSite bool) {
	cleanTitle = cleanBrowserVideoTitle(smtcTitle)
	candidates := []string{smtcTitle + " " + smtcArtist}
	lowTitle := strings.ToLower(cleanTitle)
	for _, wt := range winTitles {
		if lowTitle != "" && strings.Contains(strings.ToLower(wt), lowTitle) {
			// 找到包含当前播放标题的那个浏览器窗口标题，排最前匹配
			candidates = append([]string{wt}, candidates...)
		} else {
			candidates = append(candidates, wt)
		}
	}

	for _, text := range candidates {
		low := strings.ToLower(text)
		for _, rule := range knownBrowserSiteRules {
			for _, kw := range rule.keywords {
				if strings.Contains(low, kw) {
					return rule.label, cleanTitle, rule.isMusic, true
				}
			}
		}
	}

	return "浏览器视频", cleanTitle, false, false
}

func cleanBrowserVideoTitle(raw string) string {
	t := strings.TrimSpace(raw)
	for _, suf := range browserWinSuffixes {
		if idx := strings.Index(t, suf); idx > 0 {
			t = strings.TrimSpace(t[:idx])
		}
	}
	suffixToStrip := []string{
		"_哔哩哔哩_bilibili",
		" - 哔哩哔哩",
		"_bilibili",
		" - YouTube",
		" - Twitch",
		" - AcFun弹幕视频网",
		" - AcFun",
		" - ニコニコ動画",
	}
	for _, suf := range suffixToStrip {
		if strings.HasSuffix(t, suf) {
			t = strings.TrimSpace(strings.TrimSuffix(t, suf))
		}
	}
	return t
}
