package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 博客状态异步同步器（支持游戏、SMTC 音乐、以及浏览器/播放器视频状态）
// ============================================================

type blogHeartbeatPayload struct {
	Running      bool             `json:"running"`
	GameID       string           `json:"gameId,omitempty"`
	Display      string           `json:"display,omitempty"`
	Process      string           `json:"process,omitempty"`
	AppID        string           `json:"appId,omitempty"`
	IconBase64   string           `json:"iconBase64,omitempty"`
	UpSeconds    int64            `json:"upSeconds"`
	TodaySeconds int64            `json:"todaySeconds"`
	NowPlaying   *NowPlaying      `json:"nowPlaying"`
	NowWatching  *NowWatching     `json:"nowWatching,omitempty"`
	SteamFamily  *SteamFamilyInfo `json:"steamFamily,omitempty"`
}

type blogSnapshot struct {
	Enabled              bool
	URL                  string
	Token                string
	IntervalSec          int
	SyncMusic            bool
	IgnoreBrowserMusic   bool
	SyncVideo            bool
	VideoOnlyKnownSites  bool
	HideVideoTitleOnBlog bool

	Running      bool
	GameSyncBlog bool
	GameID       string
	Display      string
	Process      string
	AppID        string
	IconBase64   string
	UpSeconds    int64
	TodaySeconds int64
}

// BlogTestResult 供设置页「测试连接」按钮展示。
type BlogTestResult struct {
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	LatencyMS int64  `json:"latency_ms"`
}

type blogSyncer struct {
	mu                sync.Mutex
	snap              blogSnapshot
	hasSnap           bool
	notifyCh          chan struct{}
	stopCh            chan struct{}
	doneCh            chan struct{}
	client            *http.Client
	lastSentKey       string
	lastSentAt        time.Time
	lastSMTCAt      time.Time
	lastGameArtKey  string
	lastGameArtAt   time.Time
	lastMusicArtKey string
	lastMusicArtAt    time.Time
	lastVideoArtKey   string
	lastVideoArtAt    time.Time
	curMusic          *NowPlaying
	smtcVideo         *NowWatching
	curWatching       *NowWatching
}

func newBlogSyncer() *blogSyncer {
	b := &blogSyncer{
		notifyCh: make(chan struct{}, 1),
		stopCh:   make(chan struct{}),
		doneCh:   make(chan struct{}),
		client:   newWindowsAwareHTTPClient(10 * time.Second),
	}
	go b.loop()
	return b
}

func (b *blogSyncer) CurrentWatching() *NowWatching {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.curWatching == nil {
		return nil
	}
	cp := *b.curWatching
	return &cp
}

// Update 由 monitor.tick 每秒调用，完全非阻塞。
func (b *blogSyncer) Update(s blogSnapshot) {
	b.mu.Lock()
	prev := b.snap
	had := b.hasSnap
	b.snap = s
	b.hasSnap = true
	b.mu.Unlock()

	if !had ||
		prev.Enabled != s.Enabled ||
		prev.URL != s.URL ||
		prev.Token != s.Token ||
		prev.SyncMusic != s.SyncMusic ||
		prev.IgnoreBrowserMusic != s.IgnoreBrowserMusic ||
		prev.SyncVideo != s.SyncVideo ||
		prev.VideoOnlyKnownSites != s.VideoOnlyKnownSites ||
		prev.HideVideoTitleOnBlog != s.HideVideoTitleOnBlog ||
		prev.Running != s.Running ||
		prev.GameSyncBlog != s.GameSyncBlog ||
		prev.GameID != s.GameID ||
		prev.Display != s.Display ||
		(prev.IconBase64 == "" && s.IconBase64 != "") {
		select {
		case b.notifyCh <- struct{}{}:
		default:
		}
	}
}

func (b *blogSyncer) Close() {
	close(b.stopCh)
	<-b.doneCh
}

func (b *blogSyncer) loop() {
	defer close(b.doneCh)
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-b.stopCh:
			return
		case <-b.notifyCh:
			b.step(true)
		case <-ticker.C:
			b.step(false)
		}
	}
}

func (b *blogSyncer) step(forceCheck bool) {
	b.mu.Lock()
	if !b.hasSnap {
		b.mu.Unlock()
		return
	}
	s := b.snap
	b.mu.Unlock()

	now := time.Now()

	// 每 3 秒（或开关变化时）刷新一次 Windows SMTC 音乐与视频会话
	if s.SyncMusic || s.SyncVideo {
		if forceCheck || now.Sub(b.lastSMTCAt) >= 3*time.Second {
			b.lastSMTCAt = now
			np, nw, err := readMediaStateSMTC(s.SyncMusic, s.IgnoreBrowserMusic, true)
			if err == nil {
				if s.SyncMusic {
					b.curMusic = np
				} else {
					b.curMusic = nil
				}
				b.smtcVideo = nw
			}
		}
	} else {
		b.curMusic = nil
		b.smtcVideo = nil
	}

	// 优先合并浏览器扩展实时上报的视频信息（每秒实时响应）
	activeVid := resolveActiveWatching(b.smtcVideo)
	b.mu.Lock()
	b.curWatching = activeVid
	musicCopy := b.curMusic
	b.mu.Unlock()

	extOnline := ExtensionBridgeConnected()

	setLive(func(l *LiveStatus) {
		l.BlogEnabled = s.Enabled
		l.ExtensionConnected = extOnline
		if musicCopy != nil {
			l.NowPlayingTitle = musicCopy.Title
			l.NowPlayingArtist = musicCopy.Artist
			l.NowPlayingApp = musicCopy.App
		} else {
			l.NowPlayingTitle = ""
			l.NowPlayingArtist = ""
			l.NowPlayingApp = ""
		}
		if activeVid != nil {
			l.NowWatchingTitle = activeVid.Title
			l.NowWatchingArtist = activeVid.Artist
			l.NowWatchingSite = activeVid.Site
			l.NowWatchingApp = activeVid.App
			l.NowWatchingSource = activeVid.Source
			l.NowWatchingProgress = activeVid.ProgressPercent
		} else {
			l.NowWatchingTitle = ""
			l.NowWatchingArtist = ""
			l.NowWatchingSite = ""
			l.NowWatchingApp = ""
			l.NowWatchingSource = ""
			l.NowWatchingProgress = 0
		}
	})

	if !s.Enabled {
		setLive(func(l *LiveStatus) {
			l.BlogOK = false
			l.BlogErr = ""
		})
		return
	}

	endpoint := normalizeBlogHeartbeatURL(s.URL)
	if endpoint == "" || strings.TrimSpace(s.Token) == "" {
		setLive(func(l *LiveStatus) {
			l.BlogOK = false
			l.BlogErr = "请先在设置页填写博客地址与 Presence Token"
		})
		return
	}

	var blogVideo *NowWatching
	if s.SyncVideo && activeVid != nil {
		if !s.VideoOnlyKnownSites || activeVid.KnownSite {
			cp := *activeVid
			if s.HideVideoTitleOnBlog {
				siteLabel := cp.Site
				if siteLabel == "" {
					siteLabel = cp.App
				}
				if siteLabel == "" {
					siteLabel = "视频"
				}
				cp.Title = "正在观看 " + siteLabel
				cp.Artist = ""
				cp.CoverURL = ""
				cp.CoverBase64 = ""
			}
			blogVideo = &cp
		}
	}

	reportRunning := s.Running && s.GameSyncBlog

	interval := time.Duration(s.IntervalSec) * time.Second
	if interval < 5*time.Second {
		interval = 15 * time.Second
	}

	stateKey := buildBlogStateKey(s, reportRunning, musicCopy, blogVideo)
	changed := stateKey != b.lastSentKey
	due := b.lastSentAt.IsZero() || now.Sub(b.lastSentAt) >= interval
	if !due && !(changed && now.Sub(b.lastSentAt) >= 800*time.Millisecond) {
		return
	}

	// 同曲目/同视频仅在首次切歌或每 5 分钟附带一次 CoverBase64，其余心跳 0 字节封面
	var sendMusic *NowPlaying
	musicArtKey := ""
	sentMusicArt := false
	if musicCopy != nil {
		mc := *musicCopy
		musicArtKey = mc.Title + "|" + mc.Artist
		if mc.CoverBase64 != "" {
			if musicArtKey == b.lastMusicArtKey && now.Sub(b.lastMusicArtAt) < 5*time.Minute {
				mc.CoverBase64 = ""
			} else {
				sentMusicArt = true
			}
		}
		sendMusic = &mc
	}

	var sendVideo *NowWatching
	videoArtKey := ""
	sentVideoArt := false
	if blogVideo != nil {
		vc := *blogVideo
		videoArtKey = vc.Site + "|" + vc.Title
		if vc.CoverBase64 != "" {
			if videoArtKey == b.lastVideoArtKey && now.Sub(b.lastVideoArtAt) < 5*time.Minute {
				vc.CoverBase64 = ""
			} else {
				sentVideoArt = true
			}
		}
		sendVideo = &vc
	}

	payload := blogHeartbeatPayload{
		Running:      reportRunning,
		TodaySeconds: s.TodaySeconds,
		NowPlaying:   sendMusic,
		NowWatching:  sendVideo,
		SteamFamily:  cachedSteamFamilyGroup(),
	}
	gameArtKey := ""
	sentGameArt := false
	if reportRunning {
		payload.GameID = s.GameID
		payload.Display = s.Display
		payload.Process = s.Process
		payload.AppID = s.AppID
		payload.UpSeconds = s.UpSeconds
		gameArtKey = s.GameID + "|" + strings.ToLower(s.Process)
		if s.IconBase64 != "" {
			if gameArtKey != b.lastGameArtKey || now.Sub(b.lastGameArtAt) >= 5*time.Minute {
				payload.IconBase64 = s.IconBase64
				sentGameArt = true
			}
		}
	}

	b.lastSentAt = now
	if err := postBlogHeartbeat(b.client, endpoint, s.Token, payload); err != nil {
		log.Printf("[blog] 上报失败: %v", err)
		setLive(func(l *LiveStatus) {
			l.BlogOK = false
			l.BlogErr = err.Error()
		})
		return
	}

	b.lastSentKey = stateKey
	if sentGameArt {
		b.lastGameArtKey = gameArtKey
		b.lastGameArtAt = now
	}
	if !reportRunning {
		b.lastGameArtKey = ""
	}
	if sentMusicArt {
		b.lastMusicArtKey = musicArtKey
		b.lastMusicArtAt = now
	}
	if sentVideoArt {
		b.lastVideoArtKey = videoArtKey
		b.lastVideoArtAt = now
	}
	setLive(func(l *LiveStatus) {
		l.BlogOK = true
		l.BlogErr = ""
		l.BlogLastSent = time.Now().Unix()
	})
}

func buildBlogStateKey(s blogSnapshot, reportRunning bool, np *NowPlaying, nw *NowWatching) string {
	var mTitle, mArtist, vTitle, vSite string
	var mHasArt, vHasArt bool
	gHasArt := reportRunning && s.IconBase64 != ""
	if np != nil {
		mTitle = np.Title
		mArtist = np.Artist
		mHasArt = np.CoverBase64 != "" || np.CoverURL != ""
	}
	if nw != nil {
		vTitle = nw.Title
		vSite = nw.Site
		vHasArt = nw.CoverBase64 != "" || nw.CoverURL != ""
	}
	return fmt.Sprintf("%v|%s|%s|%v|%s|%s|%v|%s|%s|%v|%s|%s|%v",
		s.Enabled, s.URL, s.Token, reportRunning, s.GameID, s.Display, gHasArt, mTitle, mArtist, mHasArt, vSite, vTitle, vHasArt)
}

func postBlogHeartbeat(client *http.Client, endpoint, token string, payload blogHeartbeatPayload) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("博客地址格式无效: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Presence-Token", strings.TrimSpace(token))
	req.Header.Set("User-Agent", "GameTime/"+appVersion)

	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("网络请求失败: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return fmt.Errorf("Token 校验失败（HTTP %d），请核对博客后台 Presence Token", resp.StatusCode)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 200))
		msg := strings.TrimSpace(string(raw))
		if msg != "" {
			return fmt.Errorf("博客接口返回 HTTP %d: %s", resp.StatusCode, msg)
		}
		return fmt.Errorf("博客接口返回 HTTP %d", resp.StatusCode)
	}
	return nil
}

// testBlogHeartbeat 供设置页「测试连接」调用：用当前实时状态立即向博客发一次心跳。
func testBlogHeartbeat(rawURL, token string, syncMusic, ignoreBrowser bool) BlogTestResult {
	endpoint := normalizeBlogHeartbeatURL(rawURL)
	if endpoint == "" {
		return BlogTestResult{OK: false, Message: "请先填写博客地址"}
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return BlogTestResult{OK: false, Message: "请先填写 Presence Token"}
	}

	l := getLive()
	cfg, _ := LoadConfig()
	var np *NowPlaying
	var nw *NowWatching
	if syncMusic || cfg.SyncVideo {
		if m, v, err := readMediaStateSMTC(syncMusic, ignoreBrowser, cfg.SyncVideo); err == nil {
			np = m
			nw = v
		}
	}
	nw = resolveActiveWatching(nw)
	if !cfg.SyncVideo || (cfg.VideoOnlyKnownSites && nw != nil && !nw.KnownSite) {
		nw = nil
	} else if nw != nil && cfg.HideVideoTitleOnBlog {
		cp := *nw
		site := cp.Site
		if site == "" {
			site = "视频"
		}
		cp.Title = "正在观看 " + site
		cp.Artist = ""
		nw = &cp
	}

	disp := strings.TrimSpace(l.BlogName)
	if disp == "" {
		disp = l.Name
	}
	payload := blogHeartbeatPayload{
		Running:      l.Running,
		Display:      disp,
		Process:      l.ExeName,
		IconBase64:   l.GameIcon,
		UpSeconds:    l.Up,
		TodaySeconds: l.Today,
		NowPlaying:   np,
		NowWatching:  nw,
		SteamFamily:  cachedSteamFamilyGroup(),
	}

	start := time.Now()
	client := newWindowsAwareHTTPClient(10 * time.Second)
	err := postBlogHeartbeat(client, endpoint, token, payload)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		return BlogTestResult{
			OK:        false,
			Message:   err.Error(),
			LatencyMS: latency,
		}
	}
	setLive(func(ls *LiveStatus) {
		ls.BlogOK = true
		ls.BlogErr = ""
		ls.BlogLastSent = time.Now().Unix()
	})
	return BlogTestResult{
		OK:        true,
		Message:   fmt.Sprintf("连接成功（%d ms），博客已收到本机实时状态", latency),
		LatencyMS: latency,
	}
}
