package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

// App 暴露给前端的 API 集合。
type App struct {
	ctx       context.Context
	startTime time.Time
	version   string
}

func NewApp(version string) *App {
	return &App{startTime: time.Now(), version: version}
}

func (a *App) startup(ctx context.Context) {
	a.ctx = ctx
	if fileDropHandler != nil {
		runtime.OnFileDrop(ctx, fileDropHandler)
	}
	startTray()

	if startHiddenFlag {
		go func() {
			defer func() { _ = recover() }()
			time.Sleep(700 * time.Millisecond)
			runtime.WindowHide(ctx)
			log.Printf("[app] 已最小化到托盘（-minimized）")
		}()
	}
	log.Printf("[app] 启动完成，拖放监听已注册")
}

func (a *App) NotifyDropReady() {
	dropReady.Store(true)
	log.Printf("[app] 前端已订阅拖放（DropReady）")
}

func (a *App) DropReady() bool {
	return dropReady.Load()
}

func (a *App) TakeDropPath() string {
	dropMu.Lock()
	defer dropMu.Unlock()
	if len(dropPending) == 0 {
		return ""
	}
	p := dropPending[0]
	dropPending = dropPending[1:]
	return p
}

// ============================================================
// 配置与主题设置
// ============================================================

// GetConfig 返回当前配置（并为已添加的监控程序附加内存态真实 exe 图标）。
func (a *App) GetConfig() Config {
	cfg, err := LoadConfig()
	if err != nil {
		cfg = defaultConfig()
	}
	iconPaths := make([]string, 0, len(cfg.Games))
	for i := range cfg.Games {
		if cfg.Games[i].Exe != "" {
			iconPaths = append(iconPaths, cfg.Games[i].Exe)
		}
	}
	warmIconDataURLs(iconPaths)
	for i := range cfg.Games {
		if cfg.Games[i].Exe != "" {
			cfg.Games[i].Icon = iconDataURL(cfg.Games[i].Exe)
		}
	}
	return cfg
}

// SaveConfig 保存全局系统设置。
// 以磁盘最新的 Games / BlockedApps / AllowedApps / AppAliases / AppCategories / CustomCategories 为准，
// 防止设置页自动保存覆盖刚刚增删的程序、分类或上传开关。
func (a *App) SaveConfig(cfg Config) (Config, error) {
	if diskCfg, err := LoadConfig(); err == nil {
		cfg.Games = diskCfg.Games
		cfg.BlockedApps = diskCfg.BlockedApps
		cfg.AllowedApps = diskCfg.AllowedApps
		cfg.AppAliases = diskCfg.AppAliases
		cfg.AppCategories = diskCfg.AppCategories
		cfg.CustomCategories = diskCfg.CustomCategories
	}
	for i := range cfg.Games {
		d, err := ValidateDisplay(cfg.Games[i].Display)
		if err != nil {
			return cfg, fmt.Errorf("「%s」的显示名无效：%w", cfg.Games[i].Process, err)
		}
		cfg.Games[i].Display = d
	}
	normalizeConfig(&cfg)
	if err := SaveConfig(cfg); err != nil {
		log.Printf("[config] 保存失败: %v", err)
		return cfg, err
	}
	if cfg.AutoAddSteam {
		go func() {
			_ = AutoSyncLocalSteamGames()
		}()
	}
	log.Printf("[config] 已保存设置 (blog=%v video=%v daily=%v upload=%v auto_steam=%v)",
		cfg.BlogSyncEnabled, cfg.SyncVideo, cfg.DailyUsageEnabled, cfg.DailyUploadEnabled, cfg.AutoAddSteam)
	return a.GetConfig(), nil
}

// SaveThemeConfig 单独持久化 Miuix / Liquid Glass 桌面主题配置。
func (a *App) SaveThemeConfig(theme DesktopThemeConfig) (DesktopThemeConfig, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return theme, err
	}
	normalizeThemeConfig(&theme)
	cfg.Theme = theme
	if err := SaveConfig(cfg); err != nil {
		return cfg.Theme, err
	}
	return cfg.Theme, nil
}

// ============================================================
// 实时状态
// ============================================================

func (a *App) GetStatus() LiveStatus {
	l := getLive()
	l.Version = a.version
	l.StartedAt = a.startTime.Unix()
	cfg, _ := LoadConfig()
	l.Autostart = cfg.Autostart
	if l.Target == "" {
		l.Target = cfg.Target()
	}
	return l
}

// ============================================================
// OLED 游戏监控程序选择、文件夹/启动器智能解析与批量添加
// ============================================================

func (a *App) PickFile() ResolveResult {
	if a.ctx == nil {
		return ResolveResult{Error: "程序尚未初始化"}
	}
	p, err := runtime.OpenFileDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择要监控的游戏程序或快捷方式",
		Filters: []runtime.FileFilter{
			{DisplayName: "程序与快捷方式 (*.exe;*.lnk;*.url)", Pattern: "*.exe;*.lnk;*.url"},
			{DisplayName: "所有文件 (*.*)", Pattern: "*.*"},
		},
	})
	if err != nil {
		return ResolveResult{Error: "打开文件对话框失败：" + err.Error()}
	}
	if p == "" {
		return ResolveResult{Error: ""}
	}
	return ResolvePath(p)
}

// PickGameFolder 允许用户直接选择整个游戏文件夹（自动排除启动器，定位真实游戏主程序并开启全目录追踪）。
func (a *App) PickGameFolder() ResolveResult {
	if a.ctx == nil {
		return ResolveResult{Error: "程序尚未初始化"}
	}
	dir, err := runtime.OpenDirectoryDialog(a.ctx, runtime.OpenDialogOptions{
		Title: "选择游戏安装根目录（支持含启动器的多级目录）",
	})
	if err != nil {
		return ResolveResult{Error: "打开文件夹对话框失败：" + err.Error()}
	}
	if dir == "" {
		return ResolveResult{Error: ""}
	}
	return ResolvePath(dir)
}

func (a *App) ResolvePath(path string) ResolveResult {
	r := ResolvePath(path)
	log.Printf("[drop] 解析 %q -> kind=%s exe=%q watchDir=%q suggested=%q err=%q",
		path, r.Kind, r.Exe, r.WatchDir, r.Suggested, r.Error)
	return r
}

func (a *App) ListCandidates(appid string) []ExeCandidate {
	g := LookupSteamApp(appid)
	if g == nil || !g.Installed {
		return nil
	}
	return ListExeCandidates(g, 30)
}

func (a *App) ScanFolderCandidates(dir string) []ExeCandidate {
	return ScanDirExeCandidates(dir, 25)
}

// DiscoverApps 按类别发现可一键勾选添加的程序："running" | "steam" | "installed"。
func (a *App) DiscoverApps(kind string) []DiscoveredApp {
	cfg, err := LoadConfig()
	if err != nil {
		cfg = defaultConfig()
	}
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "running":
		return ListRunningApps(cfg)
	case "steam":
		return ListInstalledSteamGames(cfg)
	case "installed":
		return ListInstalledDesktopApps(cfg)
	default:
		return []DiscoveredApp{}
	}
}

func (a *App) AddGame(g Game) (Game, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return g, err
	}

	exe := strings.TrimSpace(g.Exe)
	if exe == "" {
		return g, fmt.Errorf("没有选择程序文件")
	}
	if st, err := os.Stat(exe); err != nil || st.IsDir() {
		return g, fmt.Errorf("程序文件不存在：%s", exe)
	}
	if abs, aerr := filepath.Abs(exe); aerr == nil {
		exe = abs
	}

	proc := filepath.Base(exe)
	if g.Process != "" {
		proc = g.Process
	}

	for _, old := range cfg.Games {
		if normPath(old.Exe) == normPath(exe) {
			return g, fmt.Errorf("「%s」已经在监控列表里了（显示名 %s）", proc, old.Display)
		}
	}

	disp := strings.TrimSpace(g.Display)
	if disp == "" {
		disp = sanitizeDisplay(strings.TrimSuffix(proc, ".exe"))
	}
	disp, err = ValidateDisplay(disp)
	if err != nil {
		return g, err
	}

	watchDir := strings.TrimSpace(g.WatchDir)
	if watchDir == "" {
		watchDir = inferSafeGameWatchDir(exe, cfg.Games, "")
	}

	ng := Game{
		ID:       newID(),
		Exe:      exe,
		AltExes:  g.AltExes,
		WatchDir: watchDir,
		Process:  proc,
		Display:  disp,
		BlogName: strings.TrimSpace(g.BlogName),
		AppID:    g.AppID,
		Source:   g.Source,
		SyncBlog: g.SyncBlog,
	}
	if ng.Source == "" {
		ng.Source = "exe"
	}

	cfg.Games = append(cfg.Games, ng)
	if err := SaveConfig(cfg); err != nil {
		return ng, err
	}
	ng.Icon = iconDataURL(ng.Exe)
	return ng, nil
}

// QuickAddCatalogAppToMonitor 从「软件选择」页一键将某款扫描到的软件/游戏加入 ESP32 OLED 游戏监控库。
func (a *App) QuickAddCatalogAppToMonitor(exePath, rawName string) (Game, error) {
	resolved := ResolvePath(exePath)
	targetExe := strings.TrimSpace(exePath)
	var altExes []string
	watchDir := ""
	if resolved.Exe != "" {
		targetExe = resolved.Exe
		altExes = resolved.AltExes
		watchDir = resolved.WatchDir
	}
	title := strings.TrimSpace(rawName)
	if title == "" {
		title = resolved.BlogName
	}
	oled := suggestOLEDName(title, filepath.Base(targetExe))
	return a.AddGame(Game{
		Exe:      targetExe,
		AltExes:  altExes,
		WatchDir: watchDir,
		Display:  oled,
		BlogName: title,
		Source:   "exe",
	})
}

// BatchAddGames 一键批量添加从「运行中 / Steam库 / 已安装程序」勾选的多款程序。
func (a *App) BatchAddGames(items []Game) (int, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return 0, err
	}
	existing := map[string]bool{}
	for _, old := range cfg.Games {
		if np := normPath(old.Exe); np != "" {
			existing[np] = true
		}
	}

	added := 0
	for _, item := range items {
		exe := strings.TrimSpace(item.Exe)
		if exe == "" {
			continue
		}
		if st, err := os.Stat(exe); err != nil || st.IsDir() {
			continue
		}
		if abs, aerr := filepath.Abs(exe); aerr == nil {
			exe = abs
		}

		// 若从列表勾入的是启动器，自动尝试解析该目录下的真实游戏本体并绑定目录
		var altExes []string
		watchDir := strings.TrimSpace(item.WatchDir)
		if isLikelyLauncherExe(exe, 0) {
			r := ResolvePath(exe)
			if r.Exe != "" && normPath(r.Exe) != normPath(exe) {
				altExes = r.AltExes
				exe = r.Exe
				watchDir = r.WatchDir
			}
		}

		np := normPath(exe)
		if existing[np] {
			continue
		}

		proc := filepath.Base(exe)
		disp := strings.TrimSpace(item.Display)
		if disp == "" {
			disp = suggestOLEDName(item.BlogName, proc)
		}
		if valid, verr := ValidateDisplay(disp); verr == nil {
			disp = valid
		} else {
			disp = sanitizeDisplay(disp)
		}

		src := strings.TrimSpace(item.Source)
		if src == "" {
			src = "exe"
		}
		if watchDir == "" {
			watchDir = inferSafeGameWatchDir(exe, cfg.Games, "")
		}
		cfg.Games = append(cfg.Games, Game{
			ID:       newID(),
			Exe:      exe,
			AltExes:  altExes,
			WatchDir: watchDir,
			Process:  proc,
			Display:  disp,
			BlogName: strings.TrimSpace(item.BlogName),
			AppID:    strings.TrimSpace(item.AppID),
			Source:   src,
		})
		existing[np] = true
		added++
	}
	if added > 0 {
		if err := SaveConfig(cfg); err != nil {
			return 0, err
		}
	}
	return added, nil
}

func (a *App) UpdateGame(g Game) (Game, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return g, err
	}
	for i := range cfg.Games {
		if cfg.Games[i].ID != g.ID {
			continue
		}
		d, err := ValidateDisplay(g.Display)
		if err != nil {
			return g, err
		}
		cfg.Games[i].Display = d
		cfg.Games[i].BlogName = strings.TrimSpace(g.BlogName)
		if g.WatchDir != "" {
			cfg.Games[i].WatchDir = strings.TrimSpace(g.WatchDir)
		}
		if g.AltExes != nil {
			cfg.Games[i].AltExes = g.AltExes
		}
		if g.SyncBlog != nil {
			cfg.Games[i].SyncBlog = g.SyncBlog
		}
		if g.Exe != "" && normPath(g.Exe) != normPath(cfg.Games[i].Exe) {
			for _, other := range cfg.Games {
				if other.ID != cfg.Games[i].ID && normPath(other.Exe) == normPath(g.Exe) {
					return g, fmt.Errorf("这个程序已经在列表里了（显示名 %s）", other.Display)
				}
			}
			// 把旧 exe 保留进 AltExes（如果原先是启动器，换绑本体后依然双向兼容）
			oldExe := cfg.Games[i].Exe
			cfg.Games[i].Exe = g.Exe
			cfg.Games[i].Process = filepath.Base(g.Exe)
			if oldExe != "" {
				cfg.Games[i].AltExes = append(cfg.Games[i].AltExes, oldExe)
			}
		}
		if err := SaveConfig(cfg); err != nil {
			return g, err
		}
		res := cfg.Games[i]
		res.Icon = iconDataURL(res.Exe)
		return res, nil
	}
	return g, fmt.Errorf("找不到这个程序（可能已被删除）")
}

// ToggleGameBlogSync 单独开关某款已添加程序是否允许上报到博客。
func (a *App) ToggleGameBlogSync(id string, allow bool) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	for i := range cfg.Games {
		if cfg.Games[i].ID == id {
			v := allow
			cfg.Games[i].SyncBlog = &v
			proc := cfg.Games[i].Process
			if err := SaveConfig(cfg); err != nil {
				return err
			}
			if proc != "" {
				_ = SetAppUploadPolicy(proc, allow)
			}
			return nil
		}
	}
	return fmt.Errorf("找不到这个程序")
}

// SetAutoAddSteam 切换「自动将本机已安装 Steam 游戏加入列表」开关，开启时立即执行一次扫描。
func (a *App) SetAutoAddSteam(on bool) (int, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return 0, err
	}
	cfg.AutoAddSteam = on
	if err := SaveConfig(cfg); err != nil {
		return 0, err
	}
	if on {
		return AutoSyncLocalSteamGames(), nil
	}
	return 0, nil
}

func (a *App) DeleteGame(id string) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	out := cfg.Games[:0]
	found := false
	for _, g := range cfg.Games {
		if g.ID == id {
			found = true
			continue
		}
		out = append(out, g)
	}
	if !found {
		return fmt.Errorf("找不到这个程序")
	}
	cfg.Games = out
	return SaveConfig(cfg)
}

func (a *App) CheckDisplay(s string) (string, string) {
	v, err := ValidateDisplay(s)
	if err != nil {
		return v, err.Error()
	}
	return v, ""
}

// ============================================================
// 全机软件预扫描、深度统计、自定义分类与按程序上传控制
// ============================================================

func (a *App) ScanCatalogApps(forceRefresh bool) []CatalogAppItem {
	return ScanCatalogApps(forceRefresh)
}

func (a *App) GetUsageBundle(days int) UsageBundleView {
	return GetUsageBundle(days)
}

func (a *App) GetDaySnapshot(date string) DaySnapshotView {
	return GetDaySnapshotView(date)
}

func (a *App) GetStats(days int) StatsResult {
	return QueryStats(days)
}

func (a *App) GetDailyUsage(date string) DailyUsageView {
	return GetDailyUsageView(date)
}

func (a *App) SetAppUploadAllowed(appID string, allow bool) error {
	return SetAppUploadPolicy(appID, allow)
}

func (a *App) BatchSetAppUpload(appIDs []string, allow bool) error {
	return BatchSetAppUploadPolicy(appIDs, allow)
}

func (a *App) SetUploadMode(mode string) error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	if mode == "whitelist" {
		cfg.UploadMode = "whitelist"
	} else {
		cfg.UploadMode = "blacklist"
	}
	return SaveConfig(cfg)
}

func (a *App) SetAppAlias(appID, alias string) error {
	id := strings.ToLower(strings.TrimSpace(appID))
	if id == "" {
		return fmt.Errorf("程序标识为空")
	}
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	if cfg.AppAliases == nil {
		cfg.AppAliases = map[string]string{}
	}
	trimmed := strings.TrimSpace(alias)
	if trimmed == "" {
		delete(cfg.AppAliases, id)
	} else {
		cfg.AppAliases[id] = trimmed
	}
	return SaveConfig(cfg)
}

// SetAppCategory 设置或重置某款程序的所属分类（categoryID 传 "" 表示恢复自动分类）。
func (a *App) SetAppCategory(appID, categoryID string) error {
	id := strings.ToLower(strings.TrimSpace(appID))
	if id == "" {
		return fmt.Errorf("程序标识为空")
	}
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	if cfg.AppCategories == nil {
		cfg.AppCategories = map[string]string{}
	}
	catID := strings.TrimSpace(categoryID)
	if catID == "" || catID == "auto" {
		delete(cfg.AppCategories, id)
	} else {
		valid := false
		for _, c := range cfg.AllCategories() {
			if c.ID == catID {
				valid = true
				break
			}
		}
		if !valid {
			return fmt.Errorf("未知分类标识：%s", catID)
		}
		cfg.AppCategories[id] = catID
	}
	return SaveConfig(cfg)
}

// ResetManualCategories 一键清除所有手动修改过的分类，恢复自动推导。
func (a *App) ResetManualCategories() error {
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	cfg.AppCategories = map[string]string{}
	return SaveConfig(cfg)
}

// SaveCustomCategory 新建或编辑自定义分类。
func (a *App) SaveCustomCategory(cat CategoryDef) ([]CategoryDef, error) {
	name := strings.TrimSpace(cat.Name)
	if name == "" {
		return nil, fmt.Errorf("分类名称不能为空")
	}
	if len([]rune(name)) > 20 {
		return nil, fmt.Errorf("分类名称最多 20 个字")
	}
	cfg, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	colorHex := strings.ToUpper(strings.TrimSpace(cat.ColorHex))
	if !isValidHexColor(colorHex) {
		colorHex = "#3482FF"
	}
	id := strings.TrimSpace(cat.ID)
	for _, bc := range BuiltinCategories() {
		if bc.ID == id {
			return nil, fmt.Errorf("不能覆盖内置分类")
		}
	}
	if id == "" {
		id = "custom_" + newID()[:8]
	}

	updated := false
	for i := range cfg.CustomCategories {
		if cfg.CustomCategories[i].ID == id {
			cfg.CustomCategories[i] = CategoryDef{
				ID:            id,
				Name:          name,
				ColorHex:      colorHex,
				DefaultUpload: cat.DefaultUpload,
				Keywords:      strings.TrimSpace(cat.Keywords),
				Builtin:       false,
			}
			updated = true
			break
		}
	}
	if !updated {
		cfg.CustomCategories = append(cfg.CustomCategories, CategoryDef{
			ID:            id,
			Name:          name,
			ColorHex:      colorHex,
			DefaultUpload: cat.DefaultUpload,
			Keywords:      strings.TrimSpace(cat.Keywords),
			Builtin:       false,
		})
	}
	if err := SaveConfig(cfg); err != nil {
		return nil, err
	}
	return cfg.AllCategories(), nil
}

// DeleteCustomCategory 删除某个自定义分类，并将归属该分类的程序自动恢复默认分类。
func (a *App) DeleteCustomCategory(categoryID string) ([]CategoryDef, error) {
	id := strings.TrimSpace(categoryID)
	if id == "" {
		return nil, fmt.Errorf("分类标识为空")
	}
	cfg, err := LoadConfig()
	if err != nil {
		return nil, err
	}
	next := make([]CategoryDef, 0, len(cfg.CustomCategories))
	for _, cc := range cfg.CustomCategories {
		if cc.ID != id {
			next = append(next, cc)
		}
	}
	cfg.CustomCategories = next
	for appKey, catKey := range cfg.AppCategories {
		if catKey == id {
			delete(cfg.AppCategories, appKey)
		}
	}
	if err := SaveConfig(cfg); err != nil {
		return nil, err
	}
	return cfg.AllCategories(), nil
}

// ExportRulesJSON 导出分类、自定义分类、别名与上传黑白名单规则 JSON 字符串。
func (a *App) ExportRulesJSON() (string, error) {
	cfg, err := LoadConfig()
	if err != nil {
		return "", err
	}
	bundle := RulesMigrationBundle{
		Version:          1,
		Platform:         "windows",
		UploadMode:       cfg.UploadMode,
		BlockedApps:      cfg.BlockedApps,
		AllowedApps:      cfg.AllowedApps,
		AppAliases:       cfg.AppAliases,
		AppCategories:    cfg.AppCategories,
		CustomCategories: cfg.CustomCategories,
	}
	b, err := json.MarshalIndent(bundle, "", "  ")
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// ImportRulesJSON 从 JSON 导入分类、别名与上传规则。
func (a *App) ImportRulesJSON(rawJSON string) error {
	var bundle RulesMigrationBundle
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawJSON)), &bundle); err != nil {
		return fmt.Errorf("规则 JSON 格式无效：%w", err)
	}
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}
	if bundle.UploadMode == "whitelist" || bundle.UploadMode == "blacklist" {
		cfg.UploadMode = bundle.UploadMode
	}
	if bundle.BlockedApps != nil {
		cfg.BlockedApps = bundle.BlockedApps
	}
	if bundle.AllowedApps != nil {
		cfg.AllowedApps = bundle.AllowedApps
	}
	if bundle.AppAliases != nil {
		for k, v := range bundle.AppAliases {
			cfg.AppAliases[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	if bundle.CustomCategories != nil {
		cfg.CustomCategories = bundle.CustomCategories
	}
	if bundle.AppCategories != nil {
		for k, v := range bundle.AppCategories {
			cfg.AppCategories[strings.ToLower(strings.TrimSpace(k))] = strings.TrimSpace(v)
		}
	}
	return SaveConfig(cfg)
}

// ApplyTelemetryPairing 一键解析并应用博客后台复制的设备配对 JSON。
func (a *App) ApplyTelemetryPairing(rawJSON string) (Config, error) {
	var p TelemetryPairingInput
	if err := json.Unmarshal([]byte(strings.TrimSpace(rawJSON)), &p); err != nil {
		return Config{}, fmt.Errorf("配对码格式无效，请在博客后台「密钥与运维」点击「复制一键配对配置」：%w", err)
	}
	if strings.TrimSpace(p.DeviceID) == "" || strings.TrimSpace(p.HmacSecret) == "" {
		return Config{}, fmt.Errorf("配对码缺少 deviceId 或 hmacSecret")
	}
	cfg, err := LoadConfig()
	if err != nil {
		return Config{}, err
	}
	if strings.TrimSpace(p.BlogURL) != "" {
		cfg.BlogURL = normalizeBlogBaseURL(p.BlogURL)
	}
	cfg.TelemetryDeviceID = strings.TrimSpace(p.DeviceID)
	cfg.TelemetrySecret = strings.TrimSpace(p.HmacSecret)
	cfg.DailyUsageEnabled = true
	cfg.DailyUploadEnabled = true
	if err := SaveConfig(cfg); err != nil {
		return cfg, err
	}
	return a.GetConfig(), nil
}

// SyncDailyUsageNow 立即加密上传指定日期（默认今日）的允许上传程序记录到博客。
func (a *App) SyncDailyUsageNow(date string) TelemetrySyncResult {
	cfg, err := LoadConfig()
	if err != nil {
		return TelemetrySyncResult{OK: false, Message: err.Error()}
	}
	return UploadDailyUsageToBlog(cfg, strings.TrimSpace(date))
}

// SyncRecentDaysUsage 一键补传近 N 天（默认 7 天）的历史每日记录到博客。
func (a *App) SyncRecentDaysUsage(days int) TelemetrySyncResult {
	return SyncRecentDaysToBlog(days)
}

// ============================================================
// 杂项与浏览器扩展文件夹快捷打开
// ============================================================

func (a *App) SetAutostart(on bool) (bool, error) {
	if err := SetAutostart(on); err != nil {
		return !on, err
	}
	syncTrayAutostart(on)
	cfg, err := LoadConfig()
	if err == nil {
		cfg.Autostart = on
		_ = SaveConfig(cfg)
	}
	return on, nil
}

func (a *App) AutostartState() bool {
	return IsAutostartOn()
}

func (a *App) OpenDataDir() error {
	dir := appDataDir()
	err := openPath(dir)
	logOpenResult("打开数据目录", dir, err)
	return err
}

func (a *App) OpenExtensionDir() error {
	exe, _ := os.Executable()
	candidates := []string{
		filepath.Join(filepath.Dir(exe), "browser-extension"),
		`D:\TOOL\GameTime-BrowserExtension`,
		`D:\Downloads\V1.4\GameTime\browser-extension`,
	}
	for _, p := range candidates {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return openPath(p)
		}
	}
	return fmt.Errorf("未找到浏览器扩展目录")
}

func (a *App) OpenGameFolder(path string) error {
	if path == "" {
		return fmt.Errorf("程序路径为空")
	}
	st, err := os.Stat(path)
	dir := path
	if err != nil || !st.IsDir() {
		dir = filepath.Dir(path)
	}
	err = openPath(dir)
	logOpenResult("打开程序目录", dir, err)
	return err
}

func (a *App) HideWindow() {
	if a.ctx == nil {
		return
	}
	runtime.WindowHide(a.ctx)
}

func (a *App) Quit() {
	shutdownApp()
}

func newID() string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b[:])
}

func (a *App) TestBlogSync(rawURL, token string, syncMusic, ignoreBrowser bool) BlogTestResult {
	return testBlogHeartbeat(rawURL, token, syncMusic, ignoreBrowser)
}

func (a *App) DumpDom(info string) {
	log.Printf("[dom] %s", info)
}
