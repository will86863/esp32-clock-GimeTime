package main

import (
	"encoding/json"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
)

// Game 一个被监控的 OLED 游戏/程序。
type Game struct {
	ID       string   `json:"id"`                  // 稳定 id（用于统计关联），程序自动生成
	Exe      string   `json:"exe"`                 // 主可执行文件完整路径
	AltExes  []string `json:"alt_exes,omitempty"`  // 额外关联的真实游戏主程序路径（解决启动器/Mod加载器/双端不同进程）
	WatchDir string   `json:"watch_dir,omitempty"` // 游戏专属根目录（非空且非 "-" 时自动匹配该目录下实际运行的游戏主进程）
	Process  string   `json:"process"`             // 进程名，如 eldenring.exe
	Display  string   `json:"display"`             // 自定义英文显示名，≤16 ASCII（用于 ESP32 OLED）
	BlogName string   `json:"blog_name,omitempty"` // 博客展示名（可选，支持中文/完整标题）
	AppID    string   `json:"appid"`               // Steam appid（非 Steam 程序为空）
	Source   string   `json:"source"`              // 来源：exe/lnk/url/steam/dir
	SyncBlog *bool    `json:"sync_blog,omitempty"` // 是否允许把该游戏状态同步到博客（默认 nil = true）
	Icon     string   `json:"icon,omitempty"`      // 仅内存态附加给前端展示，落盘时清空不占体积
}

// ShouldSyncBlog 返回该程序是否允许同步到博客。
func (g Game) ShouldSyncBlog() bool {
	return g.SyncBlog == nil || *g.SyncBlog
}

// CategoryDef 应用分类定义（对齐手机端 WillUsageSync 内置分类 + 用户自定义分类）。
type CategoryDef struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	ColorHex      string `json:"color_hex"`
	DefaultUpload bool   `json:"default_upload"`
	Keywords      string `json:"keywords,omitempty"`
	Builtin       bool   `json:"builtin"`
}

// DesktopThemeConfig 桌面端 Miuix / Liquid Glass 外观与主题配置。
type DesktopThemeConfig struct {
	ThemeMode          string  `json:"theme_mode"`           // "system" | "light" | "dark"
	MonetEnabled       bool    `json:"monet_enabled"`        // 是否启用自定义 Monet 基准色
	KeyColor           string  `json:"key_color"`            // 主题色 Hex，如 "#3482FF"
	PureBlackDark      bool    `json:"pure_black_dark"`      // 纯黑深色背景 (AMOLED)
	EnableBlur         bool    `json:"enable_blur"`          // 顶栏/导航栏/弹窗毛玻璃模糊
	PageScale          float64 `json:"page_scale"`           // 0.85 ~ 1.15
	NavStyle           string  `json:"nav_style"`            // "glass_rail" | "liquid_bottom" | "compact_rail"
	ShowSystemOverview bool    `json:"show_system_overview"` // 概览页是否包含系统与后台应用
}

// Config 程序配置。
type Config struct {
	ESP32IP              string             `json:"esp32_ip"`
	ESP32Port            int                `json:"esp32_port"`
	IntervalSec          int                `json:"interval_sec"`
	Autostart            bool               `json:"autostart"`
	StartHidden          bool               `json:"start_hidden"`
	Games                []Game             `json:"games"`
	AutoAddSteam         bool               `json:"auto_add_steam"`
	BlogSyncEnabled      bool               `json:"blog_sync_enabled"`
	BlogURL              string             `json:"blog_url"`
	BlogToken            string             `json:"blog_token"`
	BlogIntervalSec      int                `json:"blog_interval_sec"`
	SyncMusic            bool               `json:"sync_music"`
	IgnoreBrowserMusic   bool               `json:"ignore_browser_music"`
	SyncVideo            bool               `json:"sync_video"`
	VideoOnlyKnownSites  bool               `json:"video_only_known_sites"`
	HideVideoTitleOnBlog bool               `json:"hide_video_title_on_blog"`
	DailyUsageEnabled    bool               `json:"daily_usage_enabled"`
	DailyUploadEnabled   bool               `json:"daily_upload_enabled"`
	TelemetryDeviceID    string             `json:"telemetry_device_id"`
	TelemetrySecret      string             `json:"telemetry_secret"`
	IdleTimeoutSec       int                `json:"idle_timeout_sec"`
	UploadMode           string             `json:"upload_mode"` // "blacklist" | "whitelist"
	BlockedApps          []string           `json:"blocked_apps"`
	AllowedApps          []string           `json:"allowed_apps"`
	AppAliases           map[string]string  `json:"app_aliases"`
	AppCategories        map[string]string  `json:"app_categories,omitempty"`
	CustomCategories     []CategoryDef      `json:"custom_categories,omitempty"`
	Theme                DesktopThemeConfig `json:"theme"`
}

const (
	defaultBlogURL = ""
)

func defaultThemeConfig() DesktopThemeConfig {
	return DesktopThemeConfig{
		ThemeMode:          "system",
		MonetEnabled:       true,
		KeyColor:           "#3482FF",
		PureBlackDark:      false,
		EnableBlur:         true,
		PageScale:          1.0,
		NavStyle:           "glass_rail",
		ShowSystemOverview: false,
	}
}

// BuiltinCategories 返回与手机端 WillUsageSync 对齐的 9 个内置分类。
func BuiltinCategories() []CategoryDef {
	return []CategoryDef{
		{ID: "game", Name: "游戏", ColorHex: "#3482FF", DefaultUpload: true, Builtin: true},
		{ID: "video", Name: "视频影音", ColorHex: "#EC4899", DefaultUpload: true, Builtin: true},
		{ID: "music", Name: "音乐音频", ColorHex: "#F59E0B", DefaultUpload: true, Builtin: true},
		{ID: "social", Name: "社交沟通", ColorHex: "#22C55E", DefaultUpload: true, Builtin: true},
		{ID: "browser", Name: "浏览器", ColorHex: "#06B6D4", DefaultUpload: true, Builtin: true},
		{ID: "dev", Name: "创作开发", ColorHex: "#8B5CF6", DefaultUpload: true, Builtin: true},
		{ID: "tool", Name: "实用工具", ColorHex: "#14B8A6", DefaultUpload: true, Builtin: true},
		{ID: "other", Name: "日常其他", ColorHex: "#64748B", DefaultUpload: true, Builtin: true},
		{ID: "system", Name: "系统与后台", ColorHex: "#94A3B8", DefaultUpload: false, Builtin: true},
	}
}

// AllCategories 返回内置分类 + 用户自定义分类。
func (c Config) AllCategories() []CategoryDef {
	builtins := BuiltinCategories()
	out := make([]CategoryDef, 0, len(builtins)+len(c.CustomCategories))
	out = append(out, builtins...)
	for _, cc := range c.CustomCategories {
		cp := cc
		cp.Builtin = false
		if !isValidHexColor(cp.ColorHex) {
			cp.ColorHex = "#3482FF"
		}
		if strings.TrimSpace(cp.ID) != "" && strings.TrimSpace(cp.Name) != "" {
			out = append(out, cp)
		}
	}
	return out
}

func defaultConfig() Config {
	return Config{
		ESP32IP:              "192.168.5.86",
		ESP32Port:            5005,
		IntervalSec:          1,
		Autostart:            false,
		StartHidden:          true,
		Games:                []Game{},
		AutoAddSteam:         false,
		BlogSyncEnabled:      false,
		BlogURL:              defaultBlogURL,
		BlogToken:            "",
		BlogIntervalSec:      15,
		SyncMusic:            true,
		IgnoreBrowserMusic:   true,
		SyncVideo:            true,
		VideoOnlyKnownSites:  true,
		HideVideoTitleOnBlog: false,
		DailyUsageEnabled:    true,
		DailyUploadEnabled:   false,
		TelemetryDeviceID:    "",
		TelemetrySecret:      "",
		IdleTimeoutSec:       180,
		UploadMode:           "blacklist",
		BlockedApps:          []string{},
		AllowedApps:          []string{},
		AppAliases:           map[string]string{},
		AppCategories:        map[string]string{},
		CustomCategories:     []CategoryDef{},
		Theme:                defaultThemeConfig(),
	}
}

var reHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)

func isValidHexColor(s string) bool {
	return reHexColor.MatchString(strings.TrimSpace(s))
}

func normalizeThemeConfig(t *DesktopThemeConfig) {
	switch t.ThemeMode {
	case "light", "dark", "system":
	default:
		t.ThemeMode = "system"
	}
	if !isValidHexColor(t.KeyColor) {
		t.KeyColor = "#3482FF"
	}
	if t.PageScale < 0.85 || t.PageScale > 1.15 {
		if t.PageScale == 0 {
			t.PageScale = 1.0
		} else if t.PageScale < 0.85 {
			t.PageScale = 0.85
		} else {
			t.PageScale = 1.15
		}
	}
	switch t.NavStyle {
	case "glass_rail", "liquid_bottom", "compact_rail":
	default:
		t.NavStyle = "glass_rail"
	}
}

// Target 返回 ip:port 形式的 UDP 目标。
func (c Config) Target() string {
	ip := strings.TrimSpace(c.ESP32IP)
	if ip == "" {
		return ""
	}
	return fmt.Sprintf("%s:%d", ip, c.ESP32Port)
}

// BlogHeartbeatURL 返回完整的博客心跳接收接口地址。
func (c Config) BlogHeartbeatURL() string {
	return normalizeBlogHeartbeatURL(c.BlogURL)
}

// BlogTelemetryURL 返回完整的博客每日记录上报接口地址。
func (c Config) BlogTelemetryURL() string {
	return normalizeBlogTelemetryURL(c.BlogURL)
}

func isLocalOrPrivateHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if h == "localhost" || strings.HasSuffix(h, ".local") || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip := net.ParseIP(h)
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast()
}

func normalizeBlogBaseURL(raw string) string {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		return ""
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}
	u = strings.TrimSuffix(u, "/api/presence/heartbeat")
	u = strings.TrimSuffix(u, "/api/telemetry/usage")
	u = strings.TrimRight(u, "/")
	if parsed, err := url.Parse(u); err == nil && parsed.Host != "" {
		// 非本机/局域网地址强制走 https://，防止公网明文泄露 X-Presence-Token
		if strings.EqualFold(parsed.Scheme, "http") && !isLocalOrPrivateHost(parsed.Hostname()) {
			parsed.Scheme = "https"
			u = strings.TrimRight(parsed.String(), "/")
		}
	}
	return u
}

func normalizeBlogHeartbeatURL(raw string) string {
	base := normalizeBlogBaseURL(raw)
	if base == "" {
		return ""
	}
	return base + "/api/presence/heartbeat"
}

func normalizeBlogTelemetryURL(raw string) string {
	base := normalizeBlogBaseURL(raw)
	if base == "" {
		return ""
	}
	return base + "/api/telemetry/usage"
}

var (
	cfgMu   sync.RWMutex
	cfgPath string
)

func appDataDir() string {
	if d := os.Getenv("APPDATA"); d != "" {
		p := filepath.Join(d, "GameTime")
		_ = os.MkdirAll(p, 0o755)
		return p
	}
	return "."
}

func initPaths() {
	cfgPath = filepath.Join(appDataDir(), "config.json")
}

// LoadConfig 读取配置；文件不存在时写入默认配置。
func LoadConfig() (Config, error) {
	cfgMu.RLock()
	p := cfgPath
	data, err := os.ReadFile(p)
	cfgMu.RUnlock()

	cfg := defaultConfig()
	if err != nil {
		if os.IsNotExist(err) {
			_ = SaveConfig(cfg)
			return cfg, nil
		}
		return cfg, err
	}
	if err := json.Unmarshal(stripBOM(data), &cfg); err != nil {
		return defaultConfig(), fmt.Errorf("config.json 解析失败: %w", err)
	}
	normalizeConfig(&cfg)
	return cfg, nil
}

func stripBOM(b []byte) []byte {
	if len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF {
		return b[3:]
	}
	return b
}

// SaveConfig 原子写入配置（加互斥锁 + fsync + Windows 改名重试兜底）。
func SaveConfig(cfg Config) error {
	cfgMu.Lock()
	defer cfgMu.Unlock()

	p := cfgPath
	if p == "" {
		return fmt.Errorf("配置路径未初始化")
	}
	diskCopy := cfg
	normalizeConfig(&diskCopy)
	// 不把内存态 base64 图标写入 config.json
	if len(diskCopy.Games) > 0 {
		cleanGames := make([]Game, len(diskCopy.Games))
		copy(cleanGames, diskCopy.Games)
		for i := range cleanGames {
			cleanGames[i].Icon = ""
		}
		diskCopy.Games = cleanGames
	}

	data, err := json.MarshalIndent(diskCopy, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}

	tmp := p + ".tmp"
	f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}

	var renameErr error
	for i := 0; i < 6; i++ {
		if renameErr = os.Rename(tmp, p); renameErr == nil {
			return nil
		}
		time.Sleep(35 * time.Millisecond)
	}

	if err := os.WriteFile(p, data, 0o644); err == nil {
		_ = os.Remove(tmp)
		return nil
	}
	_ = os.Remove(tmp)
	return renameErr
}

func normalizeConfig(c *Config) {
	if c.ESP32Port <= 0 || c.ESP32Port > 65535 {
		c.ESP32Port = 5005
	}
	if c.IntervalSec <= 0 {
		c.IntervalSec = 1
	}
	if c.IntervalSec > 60 {
		c.IntervalSec = 60
	}
	if c.ESP32IP == "" {
		c.ESP32IP = "192.168.5.86"
	}
	c.BlogURL = normalizeBlogBaseURL(c.BlogURL)
	if c.BlogURL == "" {
		c.BlogURL = defaultBlogURL
	}
	c.BlogToken = strings.TrimSpace(c.BlogToken)
	c.TelemetryDeviceID = strings.TrimSpace(c.TelemetryDeviceID)
	c.TelemetrySecret = strings.TrimSpace(c.TelemetrySecret)
	if c.BlogIntervalSec < 5 {
		c.BlogIntervalSec = 15
	}
	if c.BlogIntervalSec > 60 {
		c.BlogIntervalSec = 60
	}
	if c.IdleTimeoutSec < 30 {
		c.IdleTimeoutSec = 180
	}
	if c.IdleTimeoutSec > 3600 {
		c.IdleTimeoutSec = 3600
	}
	if c.UploadMode != "whitelist" {
		c.UploadMode = "blacklist"
	}
	if c.BlockedApps == nil {
		c.BlockedApps = []string{}
	}
	if c.AllowedApps == nil {
		c.AllowedApps = []string{}
	}
	if c.AppAliases == nil {
		c.AppAliases = map[string]string{}
	}
	if c.AppCategories == nil {
		c.AppCategories = map[string]string{}
	}
	if c.CustomCategories == nil {
		c.CustomCategories = []CategoryDef{}
	} else {
		cleaned := make([]CategoryDef, 0, len(c.CustomCategories))
		seen := map[string]bool{}
		for _, cc := range c.CustomCategories {
			id := strings.TrimSpace(cc.ID)
			name := strings.TrimSpace(cc.Name)
			if id == "" || name == "" || seen[id] {
				continue
			}
			seen[id] = true
			colorHex := strings.ToUpper(strings.TrimSpace(cc.ColorHex))
			if !isValidHexColor(colorHex) {
				colorHex = "#3482FF"
			}
			cleaned = append(cleaned, CategoryDef{
				ID:            id,
				Name:          name,
				ColorHex:      colorHex,
				DefaultUpload: cc.DefaultUpload,
				Keywords:      strings.TrimSpace(cc.Keywords),
				Builtin:       false,
			})
		}
		c.CustomCategories = cleaned
	}
	normalizeThemeConfig(&c.Theme)

	if c.Games == nil {
		c.Games = []Game{}
	}
	for i := range c.Games {
		g := &c.Games[i]
		if g.Process == "" && g.Exe != "" {
			g.Process = filepath.Base(g.Exe)
		}
		if g.Display == "" {
			g.Display = sanitizeDisplay(strings.TrimSuffix(g.Process, ".exe"))
		}
		g.BlogName = strings.TrimSpace(g.BlogName)
		if g.BlogName != "" && (strings.Contains(g.BlogName, "快捷方式") || strings.Contains(strings.ToLower(g.BlogName), "- shortcut")) {
			if cleaned := cleanShortcutDisplayTitle(g.BlogName, g.Exe); cleaned != "" {
				g.BlogName = cleaned
			}
		}
		if len(g.AltExes) > 0 {
			seenAlt := map[string]bool{}
			if np := normPath(g.Exe); np != "" {
				seenAlt[np] = true
			}
			cleanAlts := make([]string, 0, len(g.AltExes))
			for _, ae := range g.AltExes {
				ae = strings.TrimSpace(ae)
				np := normPath(ae)
				if np == "" || seenAlt[np] {
					continue
				}
				seenAlt[np] = true
				cleanAlts = append(cleanAlts, ae)
			}
			g.AltExes = cleanAlts
		}
		g.WatchDir = strings.TrimSpace(g.WatchDir)
		if g.WatchDir == "" && g.Exe != "" {
			g.WatchDir = inferSafeGameWatchDir(g.Exe, c.Games, g.ID)
		}
	}
}

const DisplayNameMaxLen = 16

func ValidateDisplay(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", fmt.Errorf("显示名不能为空")
	}
	for _, r := range s {
		if r > 127 {
			return s, fmt.Errorf("只能使用英文/数字/符号（固件字库为 ASCII），发现非 ASCII 字符 %q", r)
		}
		if r < 32 {
			return s, fmt.Errorf("包含不可见控制字符")
		}
	}
	if len(s) > DisplayNameMaxLen {
		return s, fmt.Errorf("最多 %d 个字符，当前 %d 个（OLED 一行只有 %d 个字符宽）",
			DisplayNameMaxLen, len(s), DisplayNameMaxLen)
	}
	return s, nil
}

func sanitizeDisplay(s string) string {
	s = strings.TrimSpace(s)
	var b strings.Builder
	for _, r := range s {
		if r > 127 || r < 32 {
			continue
		}
		b.WriteRune(r)
	}
	out := strings.TrimSpace(b.String())
	if out == "" {
		out = "GAME"
	}
	if len(out) > DisplayNameMaxLen {
		out = strings.TrimSpace(out[:DisplayNameMaxLen])
	}
	if out == "" {
		out = "GAME"
	}
	return out
}
