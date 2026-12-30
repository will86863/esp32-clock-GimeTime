//go:build windows

package main

import (
	"bytes"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 每日应用、游戏与视频深度统计器 + 自定义分类 + 按程序上传过滤 + HMAC-SHA256 安全同步
//
// 对齐手机端 WillUsageSync：
//   - 单应用 24 小时分时活跃分布（HourlySeconds [24]int64）
//   - 单应用进程真实启动/会话次数（Launches）与最近活跃毫秒时间戳（LastUsedAt）
//   - 多日聚合快照（今日 / 近7天 / 近14天 / 近30天 / 任意日历单日）
//   - 内置 9 分类 + 自定义分类（关键词自动归类 + 手动覆盖 + 颜色同步）
//   - 服务端 missingIconIds 闭环自愈重传 + 近 7 天历史一键补传
// ============================================================

type DailyVideoRecord struct {
	Title         string `json:"title"`
	Artist        string `json:"artist,omitempty"`
	Site          string `json:"site,omitempty"`
	Seconds       int64  `json:"seconds"`
	LastWatchedAt int64  `json:"last_watched_at,omitempty"`
}

type DailyAppRecord struct {
	ID            string                      `json:"id"`                       // 归一化 ID（如 chrome.exe 或 video:哔哩哔哩）
	Exe           string                      `json:"exe,omitempty"`            // 本机路径（仅存本机用于提取图标，绝不上传）
	Name          string                      `json:"name"`                     // 友好显示名
	Category      string                      `json:"category,omitempty"`       // 记录时的分类标识
	Seconds       int64                       `json:"seconds"`                  // 当日累计秒数
	Launches      int                         `json:"launches,omitempty"`       // 当日启动/会话次数
	LastUsedAt    int64                       `json:"last_used_at,omitempty"`   // 最近活跃时间戳（Unix 毫秒）
	HourlySeconds [24]int64                   `json:"hourly_seconds,omitempty"` // 单应用 24 小时分布
	IsMedia       bool                        `json:"is_media,omitempty"`
	Videos        map[string]DailyVideoRecord `json:"videos,omitempty"`
}

type DailyStoreDay struct {
	Date          string                    `json:"date"` // YYYY-MM-DD
	TotalSeconds  int64                     `json:"total_seconds"`
	MediaSeconds  int64                     `json:"media_seconds"`
	HourlySeconds [24]int64                 `json:"hourly_seconds"`
	Apps          map[string]DailyAppRecord `json:"apps"`
	UpdatedAt     int64                     `json:"updated_at"`
}

type dailyUsageStoreFile struct {
	Days map[string]*DailyStoreDay `json:"days"`
}

// ==================== 兼容旧接口视图结构 ====================

type DailyAppViewItem struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Process     string `json:"process"`
	Category    string `json:"category"`
	Seconds     int64  `json:"seconds"`
	Icon        string `json:"icon"`
	IsMedia     bool   `json:"is_media"`
	AllowUpload bool   `json:"allow_upload"`
}

type DailyUsageView struct {
	Date               string             `json:"date"`
	AvailableDates     []string           `json:"available_dates"`
	TotalSeconds       int64              `json:"total_seconds"`
	GameSeconds        int64              `json:"game_seconds"`
	MediaSeconds       int64              `json:"media_seconds"`
	HourlySeconds      []int64            `json:"hourly_seconds"`
	Apps               []DailyAppViewItem `json:"apps"`
	UploadMode         string             `json:"upload_mode"`
	DailyUsageEnabled  bool               `json:"daily_usage_enabled"`
	DailyUploadEnabled bool               `json:"daily_upload_enabled"`
	TelemetryPaired    bool               `json:"telemetry_paired"`
	TelemetryDeviceID  string             `json:"telemetry_device_id"`
	LastUploadAt       int64              `json:"last_upload_at"`
	LastUploadOK       bool               `json:"last_upload_ok"`
	LastUploadMsg      string             `json:"last_upload_msg"`
}

// ==================== 新版深度多维统计视图结构（对齐手机端 WillUsageSync） ====================

type RichVideoItem struct {
	Title         string `json:"title"`
	Artist        string `json:"artist,omitempty"`
	Site          string `json:"site,omitempty"`
	Seconds       int64  `json:"seconds"`
	LastWatchedAt int64  `json:"last_watched_at,omitempty"`
}

type RichAppUsageItem struct {
	ID               string          `json:"id"`
	Name             string          `json:"name"`
	RawName          string          `json:"raw_name"`
	Process          string          `json:"process"`
	Exe              string          `json:"exe,omitempty"`
	Icon             string          `json:"icon"`
	IsMedia          bool            `json:"is_media"`
	AutoCategoryID   string          `json:"auto_category_id"`
	CategoryID       string          `json:"category_id"`
	CategoryName     string          `json:"category_name"`
	CategoryColorHex string          `json:"category_color_hex"`
	ManualCategory   bool            `json:"manual_category"`
	AllowUpload      bool            `json:"allow_upload"`
	DefaultExcluded  bool            `json:"default_excluded"`
	Monitored        bool            `json:"monitored"`
	MonitorID        string          `json:"monitor_id,omitempty"`
	OLEDDisplay      string          `json:"oled_display,omitempty"`
	Seconds          int64           `json:"seconds"`
	Launches         int             `json:"launches"`
	LastUsedAt       int64           `json:"last_used_at"`
	HourlySeconds    []int64         `json:"hourly_seconds"`
	Videos           []RichVideoItem `json:"videos,omitempty"`
}

type CategoryStatItem struct {
	CategoryID   string `json:"category_id"`
	CategoryName string `json:"category_name"`
	ColorHex     string `json:"color_hex"`
	Seconds      int64  `json:"seconds"`
	AppCount     int    `json:"app_count"`
}

type DaySnapshotView struct {
	Date                string             `json:"date"`
	TotalAllSeconds     int64              `json:"total_all_seconds"`
	TotalUserSeconds    int64              `json:"total_user_seconds"`
	TotalAllowedSeconds int64              `json:"total_allowed_seconds"`
	GameSeconds         int64              `json:"game_seconds"`
	MediaSeconds        int64              `json:"media_seconds"`
	TotalLaunches       int                `json:"total_launches"`
	HourlySeconds       []int64            `json:"hourly_seconds"`
	Categories          []CategoryStatItem `json:"categories"`
	Apps                []RichAppUsageItem `json:"apps"`
}

type GameSessionView struct {
	GameID   string `json:"game_id"`
	Process  string `json:"process"`
	Display  string `json:"display"`
	BlogName string `json:"blog_name,omitempty"`
	Exe      string `json:"exe,omitempty"`
	Start    int64  `json:"start"`
	End      int64  `json:"end"`
	Dur      int64  `json:"dur"`
	Day      string `json:"day"`
}

type UsageBundleView struct {
	Today              DaySnapshotView   `json:"today"`
	RecentDays         []DaySnapshotView `json:"recent_days"`
	AppIcons           map[string]string `json:"app_icons,omitempty"`
	RecordedDates      []string          `json:"recorded_dates"`
	Categories         []CategoryDef     `json:"categories"`
	RecentSessions     []GameSessionView `json:"recent_sessions"`
	UploadMode         string            `json:"upload_mode"`
	DailyUsageEnabled  bool              `json:"daily_usage_enabled"`
	DailyUploadEnabled bool              `json:"daily_upload_enabled"`
	TelemetryPaired    bool              `json:"telemetry_paired"`
	TelemetryDeviceID  string            `json:"telemetry_device_id"`
	BlogURL            string            `json:"blog_url"`
	LastUploadAt       int64             `json:"last_upload_at"`
	LastUploadOK       bool              `json:"last_upload_ok"`
	LastUploadMsg      string            `json:"last_upload_msg"`
}

// TelemetrySyncResult 手动触发或测试博客每日记录上报的返回结果。
type TelemetrySyncResult struct {
	OK        bool   `json:"ok"`
	Message   string `json:"message"`
	SavedApps int    `json:"saved_apps"`
	LatencyMS int64  `json:"latency_ms"`
}

// TelemetryPairingInput 博客后台复制的「一键配对配置」结构。
type TelemetryPairingInput struct {
	BlogURL    string `json:"blogUrl"`
	DeviceID   string `json:"deviceId"`
	DeviceName string `json:"deviceName"`
	Platform   string `json:"platform"`
	HmacSecret string `json:"hmacSecret"`
}

// RulesMigrationBundle 分类与上传规则剪贴板导入/导出 JSON 结构。
type RulesMigrationBundle struct {
	Version          int               `json:"version"`
	Platform         string            `json:"platform"`
	UploadMode       string            `json:"upload_mode"`
	BlockedApps      []string          `json:"blocked_apps"`
	AllowedApps      []string          `json:"allowed_apps"`
	AppAliases       map[string]string `json:"app_aliases"`
	AppCategories    map[string]string `json:"app_categories"`
	CustomCategories []CategoryDef     `json:"custom_categories"`
}

var (
	usageMu          sync.Mutex
	usageStore       = dailyUsageStoreFile{Days: map[string]*DailyStoreDay{}}
	usageStorePath   string
	usageDirty       bool
	lastUsageSaveAt  time.Time
	lastAutoUploadAt time.Time
	uploadedIconsMu  sync.Mutex
	uploadedIcons    = map[string]bool{}

	// 跟踪当日已计数过的进程实例 (dayKey|appID|createdUnix)，避免切窗口虚增启动次数
	launchTrackMu      sync.Mutex
	seenProcLaunches   = map[string]bool{}
	seenLaunchDayKey   string
	lastMediaWatchKey  = map[string]string{}
	lastMediaWatchTime = map[string]int64{}

	telemetryStatusMu sync.RWMutex
	lastTelemetryAt   int64
	lastTelemetryOK   bool
	lastTelemetryMsg  string
)

func shouldCountNewProcLaunch(dayKey, appID string, createdUnix int64) bool {
	launchTrackMu.Lock()
	defer launchTrackMu.Unlock()

	if seenLaunchDayKey != dayKey {
		seenProcLaunches = map[string]bool{}
		lastMediaWatchKey = map[string]string{}
		lastMediaWatchTime = map[string]int64{}
		seenLaunchDayKey = dayKey
	}
	// createdUnix <= 0 时按当日首次活跃记 1 次
	token := fmt.Sprintf("%s|%s|%d", dayKey, appID, createdUnix)
	if seenProcLaunches[token] {
		return false
	}
	seenProcLaunches[token] = true
	return true
}

func shouldCountNewMediaSession(dayKey, mediaID, videoTitle string, nowUnix int64) bool {
	launchTrackMu.Lock()
	defer launchTrackMu.Unlock()

	if seenLaunchDayKey != dayKey {
		seenProcLaunches = map[string]bool{}
		lastMediaWatchKey = map[string]string{}
		lastMediaWatchTime = map[string]int64{}
		seenLaunchDayKey = dayKey
	}
	normTitle := strings.ToLower(strings.TrimSpace(videoTitle))
	prevTitle := lastMediaWatchKey[mediaID]
	prevAt := lastMediaWatchTime[mediaID]
	lastMediaWatchKey[mediaID] = normTitle
	lastMediaWatchTime[mediaID] = nowUnix

	if prevTitle == "" {
		return true
	}
	if normTitle != "" && normTitle != prevTitle {
		return true
	}
	return nowUnix-prevAt > 600
}

func initDailyUsage() {
	usageStorePath = filepath.Join(appDataDir(), "daily_usage.json")
	loadDailyUsageDisk()
	changedDates := reconcileSessionsIntoDailyUsage()
	if len(changedDates) > 0 {
		flushDailyUsageDisk()
		go syncReconciledDatesToBlog(changedDates)
	}
}

func syncReconciledDatesToBlog(dates []string) {
	cfg, err := LoadConfig()
	if err != nil || !cfg.DailyUploadEnabled || strings.TrimSpace(cfg.TelemetryDeviceID) == "" || strings.TrimSpace(cfg.TelemetrySecret) == "" {
		return
	}
	sort.Strings(dates)
	for i, d := range dates {
		if i > 0 {
			time.Sleep(300 * time.Millisecond)
		}
		res := UploadDailyUsageToBlog(cfg, d)
		log.Printf("[telemetry] 历史/会话游戏时长回填同步 %s: ok=%v msg=%s", d, res.OK, res.Message)
	}
}

func projectIntervalToHourlyBuckets(dayKey string, startUnix, durSec int64, dst *[24]int64) {
	if startUnix <= 0 || durSec <= 0 || dst == nil {
		return
	}
	tDay, err := time.ParseInLocation("2006-01-02", dayKey, time.Local)
	if err != nil {
		return
	}
	dayStart := tDay.Unix()
	dayEnd := dayStart + 86400
	cur := startUnix
	end := startUnix + durSec
	if cur < dayStart {
		cur = dayStart
	}
	if end > dayEnd {
		end = dayEnd
	}
	for cur < end {
		hIdx := int((cur - dayStart) / 3600)
		if hIdx < 0 {
			hIdx = 0
		}
		if hIdx > 23 {
			hIdx = 23
		}
		bucketEnd := dayStart + int64(hIdx+1)*3600
		sliceEnd := end
		if bucketEnd < sliceEnd {
			sliceEnd = bucketEnd
		}
		if sliceEnd <= cur {
			break
		}
		dst[hIdx] += sliceEnd - cur
		if dst[hIdx] > 3600 {
			dst[hIdx] = 3600
		}
		cur = sliceEnd
	}
}

// reconcileSessionsIntoDailyUsage 将 sessions.jsonl 中记录的真实游戏进程时长、分时分布、启动次数与最后游玩时刻回填至 daily_usage.json。
func reconcileSessionsIntoDailyUsage() []string {
	sessionsMu.RLock()
	raw := make([]SessionRecord, len(sessions))
	copy(raw, sessions)
	sessionsMu.RUnlock()
	if len(raw) == 0 {
		return nil
	}

	cfg, _ := LoadConfig()
	gameByID := make(map[string]Game, len(cfg.Games))
	for _, g := range cfg.Games {
		if g.ID != "" {
			gameByID[g.ID] = g
		}
	}

	type procStart struct {
		proc  string
		start int64
	}
	seenPS := make(map[procStart]int, len(raw))
	clean := make([]SessionRecord, 0, len(raw))
	for _, r := range raw {
		procLow := strings.ToLower(strings.TrimSpace(r.Process))
		if procLow == "" || procLow == "taskmgr.exe" || isSystemNoiseProcess(procLow) || r.Dur <= 0 {
			continue
		}
		ps := procStart{proc: procLow, start: r.Start}
		if idx, exists := seenPS[ps]; exists {
			if clean[idx].GameID == r.GameID && r.Dur > clean[idx].Dur {
				clean[idx] = r
			}
			continue
		}
		seenPS[ps] = len(clean)
		clean = append(clean, r)
	}

	type dayGameAgg struct {
		gameID     string
		procLow    string
		name       string
		exe        string
		seconds    int64
		runs       int
		lastEndMs  int64
		hourlySecs [24]int64
	}
	byDayGames := make(map[string]map[string]*dayGameAgg)
	byDayHourly := make(map[string]*[24]int64)

	for _, r := range clean {
		dayKey := strings.TrimSpace(r.Day)
		if dayKey == "" && r.Start > 0 {
			dayKey = todayKey(time.Unix(r.Start, 0))
		}
		if len(dayKey) != 10 {
			continue
		}
		procLow := strings.ToLower(strings.TrimSpace(r.Process))
		gKey := r.GameID
		if gKey == "" {
			gKey = procLow
		}

		name := strings.TrimSpace(r.Display)
		exe := ""
		if g, ok := gameByID[r.GameID]; ok {
			if strings.TrimSpace(g.BlogName) != "" {
				name = strings.TrimSpace(g.BlogName)
			} else if strings.TrimSpace(g.Display) != "" {
				name = strings.TrimSpace(g.Display)
			}
			exe = g.Exe
			if g.Process != "" {
				procLow = strings.ToLower(strings.TrimSpace(g.Process))
			}
		}
		if name == "" {
			name = r.Process
		}

		dm := byDayGames[dayKey]
		if dm == nil {
			dm = make(map[string]*dayGameAgg)
			byDayGames[dayKey] = dm
		}
		agg := dm[gKey]
		if agg == nil {
			agg = &dayGameAgg{
				gameID:  r.GameID,
				procLow: procLow,
				name:    name,
				exe:     exe,
			}
			dm[gKey] = agg
		}
		agg.seconds += r.Dur
		agg.runs++
		endSec := r.End
		if endSec <= 0 && r.Start > 0 {
			endSec = r.Start + r.Dur
		}
		if endSec*1000 > agg.lastEndMs {
			agg.lastEndMs = endSec * 1000
		}
		if agg.exe == "" && exe != "" {
			agg.exe = exe
		}

		projectIntervalToHourlyBuckets(dayKey, r.Start, r.Dur, &agg.hourlySecs)

		hb := byDayHourly[dayKey]
		if hb == nil {
			hb = &[24]int64{}
			byDayHourly[dayKey] = hb
		}
		projectIntervalToHourlyBuckets(dayKey, r.Start, r.Dur, hb)
	}

	usageMu.Lock()
	defer usageMu.Unlock()

	if usageStore.Days == nil {
		usageStore.Days = map[string]*DailyStoreDay{}
	}

	var changedDates []string
	for dayKey, gamesMap := range byDayGames {
		var dayGameTotal int64
		for _, agg := range gamesMap {
			dayGameTotal += agg.seconds
		}
		day, exists := usageStore.Days[dayKey]
		if (!exists || day == nil) && dayGameTotal < 15 {
			continue
		}
		if !exists || day == nil {
			day = &DailyStoreDay{
				Date: dayKey,
				Apps: map[string]DailyAppRecord{},
			}
			usageStore.Days[dayKey] = day
		}
		if day.Apps == nil {
			day.Apps = map[string]DailyAppRecord{}
		}

		dayChanged := false
		procCount := make(map[string]int, len(gamesMap))
		for _, agg := range gamesMap {
			procCount[agg.procLow]++
		}

		for _, agg := range gamesMap {
			if agg.seconds < 10 && !exists {
				continue
			}
			appID := agg.procLow
			if existing, hasExisting := day.Apps[appID]; hasExisting {
				if procCount[agg.procLow] > 1 && !strings.EqualFold(existing.Name, agg.name) && agg.gameID != "" {
					appID = agg.procLow + "#" + agg.gameID
				}
			} else if procCount[agg.procLow] > 1 && agg.gameID != "" {
				appID = agg.procLow + "#" + agg.gameID
			}

			rec := day.Apps[appID]
			recChanged := false
			if rec.ID != appID {
				rec.ID = appID
				recChanged = true
			}
			if agg.seconds > rec.Seconds {
				rec.Seconds = agg.seconds
				recChanged = true
			}
			if agg.runs > rec.Launches {
				rec.Launches = agg.runs
				recChanged = true
			}
			if agg.lastEndMs > rec.LastUsedAt {
				rec.LastUsedAt = agg.lastEndMs
				recChanged = true
			}
			for h := 0; h < 24; h++ {
				if agg.hourlySecs[h] > rec.HourlySeconds[h] {
					rec.HourlySeconds[h] = agg.hourlySecs[h]
					recChanged = true
				}
			}
			if rec.Name == "" || appID != agg.procLow || strings.EqualFold(rec.Name, agg.procLow) {
				if rec.Name != agg.name && agg.name != "" {
					rec.Name = agg.name
					recChanged = true
				}
			} else if agg.name != "" && rec.Name != agg.name {
				rec.Name = agg.name
				recChanged = true
			}
			if rec.Exe == "" && agg.exe != "" {
				rec.Exe = agg.exe
				recChanged = true
			}
			if rec.Category != "game" {
				rec.Category = "game"
				recChanged = true
			}
			rec.IsMedia = false
			if recChanged {
				day.Apps[appID] = rec
				dayChanged = true
			}
		}

		var sumHourly int64
		if hb := byDayHourly[dayKey]; hb != nil {
			for h := 0; h < 24; h++ {
				if hb[h] > day.HourlySeconds[h] {
					day.HourlySeconds[h] = hb[h]
					dayChanged = true
				}
				sumHourly += day.HourlySeconds[h]
			}
		} else {
			for h := 0; h < 24; h++ {
				sumHourly += day.HourlySeconds[h]
			}
		}

		minWall := sumHourly
		if dayGameTotal > minWall {
			minWall = dayGameTotal
		}
		if minWall > 86400 {
			minWall = 86400
		}
		if minWall > day.TotalSeconds {
			day.TotalSeconds = minWall
			dayChanged = true
		}

		if dayChanged {
			day.UpdatedAt = time.Now().Unix()
			usageDirty = true
			changedDates = append(changedDates, dayKey)
		}
	}

	sort.Strings(changedDates)
	return changedDates
}

func loadDailyUsageDisk() {
	usageMu.Lock()
	defer usageMu.Unlock()

	data, err := os.ReadFile(usageStorePath)
	if err != nil {
		return
	}
	var parsed dailyUsageStoreFile
	if json.Unmarshal(stripBOM(data), &parsed) == nil && parsed.Days != nil {
		for _, d := range parsed.Days {
			if d != nil && d.Apps == nil {
				d.Apps = map[string]DailyAppRecord{}
			}
		}
		usageStore = parsed
	}
}

func flushDailyUsageDisk() {
	usageMu.Lock()
	if !usageDirty || usageStorePath == "" {
		usageMu.Unlock()
		return
	}
	if len(usageStore.Days) > 370 {
		keys := make([]string, 0, len(usageStore.Days))
		for k := range usageStore.Days {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, oldK := range keys[:len(keys)-365] {
			delete(usageStore.Days, oldK)
		}
	}
	data, err := json.MarshalIndent(usageStore, "", "  ")
	usageDirty = false
	lastUsageSaveAt = time.Now()
	usageMu.Unlock()

	if err != nil {
		return
	}
	tmp := usageStorePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err == nil {
		if os.Rename(tmp, usageStorePath) != nil {
			_ = os.WriteFile(usageStorePath, data, 0o644)
			_ = os.Remove(tmp)
		}
	}
}

// recordDailyUsageTick 由监控主循环按 deltaSec 调用：
//   - 已加入监控的游戏（含目录子树/父子派生匹配）：只要真实游戏进程运行中即每秒累计；
//   - 普通软件：仅在前台激活且用户未长时间离开键鼠时累计；
//   - 完整累计单应用 HourlySeconds[hour]、真实进程启动次数 Launches 与最近活跃时间戳 LastUsedAt。
func recordDailyUsageTick(cfg Config, deltaSec int64, runningInsts []runningGameInst, watching *NowWatching) {
	if !cfg.DailyUsageEnabled || deltaSec <= 0 {
		return
	}
	if deltaSec > 15 {
		deltaSec = 1
	}

	now := time.Now()
	nowUnix := now.Unix()
	nowMs := now.UnixMilli()
	dayKey := todayKey(now)
	idle := userIdleSeconds()
	videoActive := watching != nil && watching.Title != ""
	hasGames := len(runningInsts) > 0

	if !hasGames && !videoActive && idle > cfg.IdleTimeoutSec {
		if cfg.DailyUploadEnabled && cfg.TelemetryDeviceID != "" && cfg.TelemetrySecret != "" {
			if lastAutoUploadAt.IsZero() || time.Since(lastAutoUploadAt) >= 5*time.Minute {
				lastAutoUploadAt = now
				go func() {
					_ = UploadDailyUsageToBlog(cfg, dayKey)
				}()
			}
		}
		return
	}

	var exePath, procName string
	var fgCreatedUnix int64
	if idle <= cfg.IdleTimeoutSec {
		exePath, procName, _, fgCreatedUnix = foregroundAppInfo()
	}
	hour := now.Hour()

	usageMu.Lock()
	day, ok := usageStore.Days[dayKey]
	if !ok || day == nil {
		day = &DailyStoreDay{
			Date: dayKey,
			Apps: map[string]DailyAppRecord{},
		}
		usageStore.Days[dayKey] = day
	}

	anyActivity := false
	// 记录所有关联的运行中游戏进程名（含原启动器名、AltExes、子目录实际运行进程名），防止第 2 步前台重复计费
	runningGameProcSet := make(map[string]bool, len(runningInsts)*3)
	recordedGameIDs := make(map[string]bool, len(runningInsts))

	// 统计配置中是否存在同引擎多款不同游戏共用同一进程名（如多部 SiglusEngine_CHS.exe 或 AdvHD.exe）
	cfgProcCounts := make(map[string]int, len(cfg.Games))
	for _, cg := range cfg.Games {
		cp := strings.ToLower(strings.TrimSpace(cg.Process))
		if cp == "" && cg.Exe != "" {
			cp = strings.ToLower(filepath.Base(cg.Exe))
		}
		if cp != "" {
			cfgProcCounts[cp]++
		}
	}

	// 1. 已监控的游戏
	for _, inst := range runningInsts {
		g := inst.Game
		if g == nil {
			continue
		}
		proc := strings.TrimSpace(g.Process)
		if proc == "" && g.Exe != "" {
			proc = filepath.Base(g.Exe)
		}
		lowProc := strings.ToLower(proc)
		if lowProc == "" {
			continue
		}
		appID := lowProc
		if cfgProcCounts[lowProc] > 1 && g.ID != "" {
			if _, hasLegacyPlain := day.Apps[lowProc]; !hasLegacyPlain || !strings.EqualFold(day.Apps[lowProc].Name, g.BlogNameOrDisplay()) {
				appID = lowProc + "#" + g.ID
			}
		}
		if recordedGameIDs[appID] {
			continue
		}
		recordedGameIDs[appID] = true
		runningGameProcSet[lowProc] = true
		if inst.Proc != nil && inst.Proc.Name != "" {
			runningGameProcSet[strings.ToLower(strings.TrimSpace(inst.Proc.Name))] = true
		}
		for _, alt := range g.AltExes {
			if b := strings.ToLower(strings.TrimSpace(filepath.Base(alt))); b != "" {
				runningGameProcSet[b] = true
			}
		}

		friendly := strings.TrimSpace(g.BlogName)
		if friendly == "" {
			friendly = strings.TrimSpace(g.Display)
		}
		if friendly == "" {
			friendly = friendlyNameForExe(g.Exe, proc, &cfg)
		}
		if alias, hasAlias := cfg.AppAliases[appID]; hasAlias && strings.TrimSpace(alias) != "" {
			friendly = strings.TrimSpace(alias)
		}

		rec := day.Apps[appID]
		rec.ID = appID
		if g.Exe != "" {
			rec.Exe = g.Exe
		} else if inst.Proc != nil && inst.Proc.Path != "" {
			rec.Exe = inst.Proc.Path
		}
		rec.Name = friendly
		rec.Category = "game"
		rec.Seconds += deltaSec
		rec.HourlySeconds[hour] += deltaSec
		if rec.HourlySeconds[hour] > 3600 {
			rec.HourlySeconds[hour] = 3600
		}
		rec.LastUsedAt = nowMs
		if shouldCountNewProcLaunch(dayKey, appID, inst.CreatedUnix) || rec.Launches <= 0 {
			rec.Launches++
		}
		rec.IsMedia = false
		day.Apps[appID] = rec
		anyActivity = true
	}

	// 2. 非游戏普通软件：仅在前台激活且未挂机离开时累计
	if procName != "" && !isSystemNoiseProcess(procName) {
		fgID := strings.ToLower(procName)
		if !runningGameProcSet[fgID] {
			friendly := friendlyNameForExe(exePath, procName, &cfg)
			cat, _, _ := resolveAppCategoryDetail(fgID, friendly, &cfg, false)

			rec := day.Apps[fgID]
			rec.ID = fgID
			if exePath != "" {
				rec.Exe = exePath
			}
			rec.Name = friendly
			rec.Category = cat.ID
			rec.Seconds += deltaSec
			rec.HourlySeconds[hour] += deltaSec
			if rec.HourlySeconds[hour] > 3600 {
				rec.HourlySeconds[hour] = 3600
			}
			rec.LastUsedAt = nowMs
			if shouldCountNewProcLaunch(dayKey, fgID, fgCreatedUnix) || rec.Launches <= 0 {
				rec.Launches++
			}
			rec.IsMedia = false
			day.Apps[fgID] = rec
			anyActivity = true
		}
	}

	// 3. 视频播放时长（分站点，如 video:哔哩哔哩 / video:youtube，并记录具体观看视频与时长）
	if videoActive {
		site := strings.TrimSpace(watching.Site)
		if site == "" {
			site = strings.TrimSpace(watching.App)
		}
		if site == "" {
			site = "视频播放"
		}
		isBrowserSource := watching.Source == "extension" || strings.EqualFold(watching.App, "Chrome") || strings.EqualFold(watching.App, "Edge") || strings.EqualFold(watching.App, "Firefox") || strings.EqualFold(watching.App, "Brave")
		day.MediaSeconds += deltaSec
		anyActivity = true
		if isBrowserSource {
			mediaID := "video:" + strings.ToLower(site)
			displayName := site + " (网页视频)"
			if alias, ok := cfg.AppAliases[mediaID]; ok && strings.TrimSpace(alias) != "" {
				displayName = strings.TrimSpace(alias)
			}
			mrec := day.Apps[mediaID]
			mrec.ID = mediaID
			mrec.Name = displayName
			mrec.Category = "video"
			mrec.Seconds += deltaSec
			mrec.HourlySeconds[hour] += deltaSec
			if mrec.HourlySeconds[hour] > 3600 {
				mrec.HourlySeconds[hour] = 3600
			}
			mrec.LastUsedAt = nowMs
			if shouldCountNewMediaSession(dayKey, mediaID, watching.Title, nowUnix) || mrec.Launches <= 0 {
				mrec.Launches++
			}
			mrec.IsMedia = true
			appendVideoWatchRecord(&mrec, watching, deltaSec, nowMs)
			day.Apps[mediaID] = mrec
		} else {
			targetID := ""
			fgLow := strings.ToLower(procName)
			if fgLow != "" {
				if fgRec, ok := day.Apps[fgLow]; ok && fgRec.Category == "video" {
					targetID = fgLow
				}
			}
			if targetID == "" {
				appHint := strings.ToLower(strings.TrimSpace(watching.App))
				siteHint := strings.ToLower(site)
				for idKey, appRec := range day.Apps {
					if appRec.Category != "video" || appRec.IsMedia {
						continue
					}
					lowName := strings.ToLower(appRec.Name)
					if (appHint != "" && (strings.Contains(idKey, appHint) || strings.Contains(lowName, appHint))) ||
						(siteHint != "" && (strings.Contains(idKey, siteHint) || strings.Contains(lowName, siteHint))) {
						targetID = idKey
						break
					}
				}
			}
			if targetID != "" {
				vrec := day.Apps[targetID]
				vrec.LastUsedAt = nowMs
				appendVideoWatchRecord(&vrec, watching, deltaSec, nowMs)
				day.Apps[targetID] = vrec
			} else {
				mediaID := "video:" + strings.ToLower(site)
				displayName := site
				if alias, ok := cfg.AppAliases[mediaID]; ok && strings.TrimSpace(alias) != "" {
					displayName = strings.TrimSpace(alias)
				}
				mrec := day.Apps[mediaID]
				mrec.ID = mediaID
				mrec.Name = displayName
				mrec.Category = "video"
				mrec.Seconds += deltaSec
				mrec.HourlySeconds[hour] += deltaSec
				if mrec.HourlySeconds[hour] > 3600 {
					mrec.HourlySeconds[hour] = 3600
				}
				mrec.LastUsedAt = nowMs
				if shouldCountNewMediaSession(dayKey, mediaID, watching.Title, nowUnix) || mrec.Launches <= 0 {
					mrec.Launches++
				}
				mrec.IsMedia = true
				appendVideoWatchRecord(&mrec, watching, deltaSec, nowMs)
				day.Apps[mediaID] = mrec
			}
		}
	}

	// 4. 墙钟去重总时长
	if anyActivity {
		day.TotalSeconds += deltaSec
		day.HourlySeconds[hour] += deltaSec
		if day.HourlySeconds[hour] > 3600 {
			day.HourlySeconds[hour] = 3600
		}
		day.UpdatedAt = nowUnix
		usageDirty = true
	}

	needFlush := usageDirty && time.Since(lastUsageSaveAt) >= 20*time.Second
	usageMu.Unlock()

	if needFlush {
		flushDailyUsageDisk()
	}

	if cfg.DailyUploadEnabled && cfg.TelemetryDeviceID != "" && cfg.TelemetrySecret != "" {
		if lastAutoUploadAt.IsZero() || time.Since(lastAutoUploadAt) >= 5*time.Minute {
			lastAutoUploadAt = now
			go func() {
				_ = UploadDailyUsageToBlog(cfg, dayKey)
			}()
		}
	}
}

var systemUtilityProcs = map[string]bool{
	"taskmgr.exe": true, "regedit.exe": true, "mmc.exe": true,
	"control.exe": true, "msiexec.exe": true, "services.exe": true,
	"perfmon.exe": true, "resmon.exe": true, "cleanmgr.exe": true,
	"dxdiag.exe": true, "msinfo32.exe": true,
}

func inferAutoCategoryID(appID, name string, cfg *Config, isMedia bool) string {
	lowID := strings.ToLower(strings.TrimSpace(appID))
	baseProc := lowID
	if idx := strings.IndexByte(baseProc, '#'); idx > 0 {
		baseProc = baseProc[:idx]
	}

	if isMedia || strings.HasPrefix(lowID, "video:") {
		return "video"
	}
	if systemUtilityProcs[baseProc] || isSystemNoiseProcess(baseProc) {
		return "system"
	}

	// 1. 优先匹配用户自定义分类配置的关键词（逗号分隔）
	if cfg != nil && len(cfg.CustomCategories) > 0 {
		hay := strings.ToLower(baseProc + " " + name)
		for _, cc := range cfg.CustomCategories {
			if strings.TrimSpace(cc.Keywords) == "" {
				continue
			}
			for _, kw := range strings.Split(cc.Keywords, ",") {
				kw = strings.ToLower(strings.TrimSpace(kw))
				if kw != "" && strings.Contains(hay, kw) {
					return cc.ID
				}
			}
		}
	}

	// 2. Steam 客户端本身归为工具而非游戏
	switch baseProc {
	case "steam.exe", "steamwebhelper.exe", "steamservice.exe", "steamerrorreporter.exe", "gametime.exe", "gameoverlayui.exe":
		return "tool"
	}

	// 3. 已在 OLED 游戏监控列表中的条目归为游戏
	if cfg != nil {
		for _, g := range cfg.Games {
			if strings.EqualFold(g.Process, baseProc) {
				return "game"
			}
			for _, alt := range g.AltExes {
				if strings.EqualFold(filepath.Base(alt), baseProc) {
					return "game"
				}
			}
		}
	}

	// 4. 内置常见分类规则
	s := strings.ToLower(baseProc + " " + name)
	switch {
	case strings.Contains(s, "potplayer") || strings.Contains(s, "vlc") || strings.Contains(s, "mpv") || strings.Contains(s, "bilibili") || strings.Contains(s, "qqlive") || strings.Contains(s, "iqiyi") || strings.Contains(s, "zyplayer"):
		return "video"
	case strings.Contains(s, "cloudmusic") || strings.Contains(s, "qqmusic") || strings.Contains(s, "spotify") || strings.Contains(s, "foobar") || strings.Contains(s, "kugou") || strings.Contains(s, "kuwo") || strings.Contains(s, "applemusic"):
		return "music"
	case strings.Contains(s, "wechat") || strings.Contains(s, "weixin") || strings.Contains(s, "qq.exe") || strings.Contains(s, "tim.exe") || strings.Contains(s, "telegram") || strings.Contains(s, "discord") || strings.Contains(s, "kook") || strings.Contains(s, "feishu") || strings.Contains(s, "dingtalk"):
		return "social"
	case strings.Contains(s, "chrome") || strings.Contains(s, "msedge") || strings.Contains(s, "firefox") || strings.Contains(s, "brave") || strings.Contains(s, "arc.exe") || strings.Contains(s, "vivaldi") || strings.Contains(s, "opera"):
		return "browser"
	case strings.Contains(s, "code.exe") || strings.Contains(s, "cursor") || strings.Contains(s, "antigravity") || strings.Contains(s, "idea64") || strings.Contains(s, "goland") || strings.Contains(s, "pycharm") || strings.Contains(s, "webstorm") || strings.Contains(s, "clion") || strings.Contains(s, "devenv") || strings.Contains(s, "windowsterminal") || strings.Contains(s, "powershell") || strings.Contains(s, "pwsh") || strings.Contains(s, "obsidian") || strings.Contains(s, "photoshop") || strings.Contains(s, "premiere") || strings.Contains(s, "blender") || strings.Contains(s, "cinema 4d"):
		return "dev"
	case strings.Contains(s, "shipping.exe") || strings.Contains(s, "siglusengine") || strings.Contains(s, "bgi.exe") || strings.Contains(s, "krkr") || strings.Contains(s, "yuanshen") || strings.Contains(s, "starrail") || strings.Contains(s, "zenlesszonezero") || strings.Contains(s, "client-win64") || strings.Contains(s, "game"):
		return "game"
	case strings.Contains(s, "clash") || strings.Contains(s, "v2ray") || strings.Contains(s, "surfshark") || strings.Contains(s, "snipaste") || strings.Contains(s, "everything") || strings.Contains(s, "bandizip") || strings.Contains(s, "7z") || strings.Contains(s, "winrar") || strings.Contains(s, "idman") || strings.Contains(s, "parsec") || strings.Contains(s, "nutstore") || strings.Contains(s, "baidunetdisk"):
		return "tool"
	default:
		return "other"
	}
}

func resolveAppCategoryDetail(appID, name string, cfg *Config, isMedia bool) (cat CategoryDef, autoCatID string, isManual bool) {
	allCats := BuiltinCategories()
	if cfg != nil {
		allCats = cfg.AllCategories()
	}
	catByID := make(map[string]CategoryDef, len(allCats))
	for _, c := range allCats {
		catByID[c.ID] = c
	}

	autoCatID = inferAutoCategoryID(appID, name, cfg, isMedia)
	if _, ok := catByID[autoCatID]; !ok {
		autoCatID = "other"
	}

	lowID := strings.ToLower(strings.TrimSpace(appID))
	baseProc := lowID
	if idx := strings.IndexByte(baseProc, '#'); idx > 0 {
		baseProc = baseProc[:idx]
	}

	if cfg != nil && len(cfg.AppCategories) > 0 {
		if manualID, ok := cfg.AppCategories[lowID]; ok && manualID != "" {
			if mc, exists := catByID[manualID]; exists {
				return mc, autoCatID, true
			}
		}
		if baseProc != lowID {
			if manualID, ok := cfg.AppCategories[baseProc]; ok && manualID != "" {
				if mc, exists := catByID[manualID]; exists {
					return mc, autoCatID, true
				}
			}
		}
	}

	return catByID[autoCatID], autoCatID, false
}

func classifyLocalAppCategory(appID, name string, cfg *Config, isMedia bool) string {
	cat, _, _ := resolveAppCategoryDetail(appID, name, cfg, isMedia)
	return cat.ID
}

// isAppAllowedToUpload 判断指定 appID 当前是否允许上传到博客。
func isAppAllowedToUpload(appID string, cfg Config) bool {
	cat, _, _ := resolveAppCategoryDetail(appID, appID, &cfg, strings.HasPrefix(strings.ToLower(appID), "video:"))
	return isRecordAllowedToUploadWithCat(appID, cat, cfg)
}

func isRecordAllowedToUpload(appID, recordCategory string, cfg Config) bool {
	cat, _, isManual := resolveAppCategoryDetail(appID, appID, &cfg, strings.HasPrefix(strings.ToLower(appID), "video:"))
	if !isManual && recordCategory == "game" {
		for _, bc := range BuiltinCategories() {
			if bc.ID == "game" {
				cat = bc
				break
			}
		}
	}
	return isRecordAllowedToUploadWithCat(appID, cat, cfg)
}

func isRecordAllowedToUploadWithCat(appID string, cat CategoryDef, cfg Config) bool {
	id := strings.ToLower(strings.TrimSpace(appID))
	baseProc := id
	if idx := strings.IndexByte(baseProc, '#'); idx > 0 {
		baseProc = baseProc[:idx]
	}
	if id == "" || isSystemNoiseProcess(baseProc) {
		return false
	}
	for _, b := range cfg.BlockedApps {
		tb := strings.ToLower(strings.TrimSpace(b))
		if tb == id || tb == baseProc {
			return false
		}
	}
	for _, g := range cfg.Games {
		if strings.EqualFold(g.Process, baseProc) && !g.ShouldSyncBlog() {
			return false
		}
	}
	for _, a := range cfg.AllowedApps {
		ta := strings.ToLower(strings.TrimSpace(a))
		if ta == id || ta == baseProc {
			return true
		}
	}

	if cfg.UploadMode == "whitelist" {
		for _, g := range cfg.Games {
			if strings.EqualFold(g.Process, baseProc) && g.ShouldSyncBlog() {
				return true
			}
		}
		return cat.ID == "game"
	}

	return cat.DefaultUpload
}

// SetAppUploadPolicy 在本地配置中切换某个程序是否允许上传到博客。
func SetAppUploadPolicy(appID string, allow bool) error {
	return BatchSetAppUploadPolicy([]string{appID}, allow)
}

// BatchSetAppUploadPolicy 批量切换一批程序是否允许上传到博客（单次原子落盘，零卡顿）。
func BatchSetAppUploadPolicy(appIDs []string, allow bool) error {
	if len(appIDs) == 0 {
		return nil
	}
	cfg, err := LoadConfig()
	if err != nil {
		return err
	}

	targets := make(map[string]bool, len(appIDs))
	for _, raw := range appIDs {
		id := strings.ToLower(strings.TrimSpace(raw))
		if id != "" {
			targets[id] = true
		}
	}
	if len(targets) == 0 {
		return nil
	}

	removeTargets := func(slice []string) []string {
		out := make([]string, 0, len(slice))
		for _, s := range slice {
			low := strings.ToLower(strings.TrimSpace(s))
			if !targets[low] {
				out = append(out, s)
			}
		}
		return out
	}

	cfg.AllowedApps = removeTargets(cfg.AllowedApps)
	cfg.BlockedApps = removeTargets(cfg.BlockedApps)

	if allow {
		for id := range targets {
			cfg.AllowedApps = append(cfg.AllowedApps, id)
		}
	} else {
		for id := range targets {
			cfg.BlockedApps = append(cfg.BlockedApps, id)
		}
	}

	for i := range cfg.Games {
		procLow := strings.ToLower(strings.TrimSpace(cfg.Games[i].Process))
		if targets[procLow] {
			v := allow
			cfg.Games[i].SyncBlog = &v
		}
	}

	return SaveConfig(cfg)
}

// buildDaySnapshotLocked 在持有读取的数据副本后构建单日完整深度视图。
func buildDaySnapshotFromDay(dateStr string, day *DailyStoreDay, cfg Config, monitorByProc map[string]Game) DaySnapshotView {
	hourly := make([]int64, 24)
	var dayWallSec, dayMediaSec int64
	var rawRecords []DailyAppRecord

	if day != nil {
		dayWallSec = day.TotalSeconds
		dayMediaSec = day.MediaSeconds
		for i := 0; i < 24; i++ {
			hourly[i] = day.HourlySeconds[i]
		}
		rawRecords = make([]DailyAppRecord, 0, len(day.Apps))
		for _, r := range day.Apps {
			cp := r
			if len(r.Videos) > 0 {
				cp.Videos = make(map[string]DailyVideoRecord, len(r.Videos))
				for vk, vv := range r.Videos {
					cp.Videos[vk] = vv
				}
			}
			rawRecords = append(rawRecords, cp)
		}
	}

	// 预先并发预热当日应用图标
	iconPaths := make([]string, 0, len(rawRecords))
	for _, r := range rawRecords {
		if r.Exe != "" && r.Seconds > 0 {
			iconPaths = append(iconPaths, r.Exe)
		}
	}
	warmIconDataURLs(iconPaths)

	type catAgg struct {
		def     CategoryDef
		seconds int64
		count   int
	}
	catMap := map[string]*catAgg{}

	apps := make([]RichAppUsageItem, 0, len(rawRecords))
	var sumAllFg, sumUserFg, sumAllowedFg, gameSec, videoSec int64
	var totalLaunches int
	var sumAppHourly [24]int64

	gameByID := make(map[string]Game, len(cfg.Games))
	for _, g := range cfg.Games {
		if g.ID != "" {
			gameByID[g.ID] = g
		}
	}

	for _, r := range rawRecords {
		if r.Seconds <= 0 {
			continue
		}
		baseID := strings.ToLower(strings.TrimSpace(r.ID))
		baseProc := baseID
		explicitGameID := ""
		if idx := strings.IndexByte(baseProc, '#'); idx > 0 {
			explicitGameID = strings.TrimSpace(r.ID[idx+1:])
			baseProc = baseProc[:idx]
		}

		rawName := strings.TrimSpace(r.Name)
		if rawName == "" {
			if r.Exe != "" {
				rawName = friendlyNameForExe(r.Exe, baseProc, nil)
			} else {
				rawName = r.ID
			}
		}
		displayName := rawName
		if alias, ok := cfg.AppAliases[baseID]; ok && strings.TrimSpace(alias) != "" {
			displayName = strings.TrimSpace(alias)
		} else if alias, ok := cfg.AppAliases[baseProc]; ok && strings.TrimSpace(alias) != "" {
			displayName = strings.TrimSpace(alias)
		}

		cat, autoCatID, isManual := resolveAppCategoryDetail(baseID, displayName, &cfg, r.IsMedia)
		if !isManual && r.Category == "game" && cat.ID != "game" {
			for _, bc := range BuiltinCategories() {
				if bc.ID == "game" {
					cat = bc
					autoCatID = "game"
					break
				}
			}
		}

		allow := isRecordAllowedToUploadWithCat(baseID, cat, cfg)

		icon := ""
		exePath := r.Exe
		var monGame Game
		var isMon bool
		if explicitGameID != "" {
			monGame, isMon = gameByID[explicitGameID]
		}
		if !isMon {
			monGame, isMon = monitorByProc[baseProc]
		}
		monID := ""
		oledDisp := ""
		if isMon {
			monID = monGame.ID
			oledDisp = monGame.Display
			if exePath == "" {
				exePath = monGame.Exe
			}
		}
		if exePath != "" {
			icon = iconDataURL(exePath)
		}

		appHourly := make([]int64, 24)
		var appHourSum int64
		for h := 0; h < 24; h++ {
			appHourly[h] = r.HourlySeconds[h]
			appHourSum += r.HourlySeconds[h]
			sumAppHourly[h] += r.HourlySeconds[h]
		}
		// 对尚未记录单应用分时桶的旧版历史软件条目，若存在 LastUsedAt 则柔和落入对应小时桶
		if appHourSum == 0 && r.Seconds > 0 && r.LastUsedAt > 0 {
			h := time.UnixMilli(r.LastUsedAt).In(time.Local).Hour()
			sec := r.Seconds
			if sec > 3600 {
				sec = 3600
			}
			appHourly[h] = sec
		}

		launches := r.Launches
		if launches <= 0 && r.Seconds > 0 {
			launches = 1
		}
		totalLaunches += launches

		var videos []RichVideoItem
		if len(r.Videos) > 0 {
			videos = make([]RichVideoItem, 0, len(r.Videos))
			for _, v := range r.Videos {
				if v.Seconds <= 0 || strings.TrimSpace(v.Title) == "" {
					continue
				}
				videos = append(videos, RichVideoItem{
					Title:         v.Title,
					Artist:        v.Artist,
					Site:          v.Site,
					Seconds:       v.Seconds,
					LastWatchedAt: v.LastWatchedAt,
				})
			}
			sort.Slice(videos, func(i, j int) bool {
				if videos[i].Seconds != videos[j].Seconds {
					return videos[i].Seconds > videos[j].Seconds
				}
				return videos[i].LastWatchedAt > videos[j].LastWatchedAt
			})
		}

		if cat.ID == "game" {
			gameSec += r.Seconds
		}
		if r.IsMedia || cat.ID == "video" {
			videoSec += r.Seconds
		}
		if !r.IsMedia {
			sumAllFg += r.Seconds
			if cat.ID != "system" {
				sumUserFg += r.Seconds
			}
			if allow {
				sumAllowedFg += r.Seconds
			}
		}

		ca := catMap[cat.ID]
		if ca == nil {
			ca = &catAgg{def: cat}
			catMap[cat.ID] = ca
		}
		ca.seconds += r.Seconds
		ca.count++

		apps = append(apps, RichAppUsageItem{
			ID:               r.ID,
			Name:             displayName,
			RawName:          rawName,
			Process:          baseProc,
			Exe:              exePath,
			Icon:             icon,
			IsMedia:          r.IsMedia,
			AutoCategoryID:   autoCatID,
			CategoryID:       cat.ID,
			CategoryName:     cat.Name,
			CategoryColorHex: cat.ColorHex,
			ManualCategory:   isManual,
			AllowUpload:      allow,
			DefaultExcluded:  !cat.DefaultUpload,
			Monitored:        isMon,
			MonitorID:        monID,
			OLEDDisplay:      oledDisp,
			Seconds:          r.Seconds,
			Launches:         launches,
			LastUsedAt:       r.LastUsedAt,
			HourlySeconds:    appHourly,
			Videos:           videos,
		})
	}

	sort.Slice(apps, func(i, j int) bool {
		if apps[i].Seconds != apps[j].Seconds {
			return apps[i].Seconds > apps[j].Seconds
		}
		return apps[i].LastUsedAt > apps[j].LastUsedAt
	})

	cats := make([]CategoryStatItem, 0, len(catMap))
	for _, ca := range catMap {
		if ca.seconds <= 0 {
			continue
		}
		cats = append(cats, CategoryStatItem{
			CategoryID:   ca.def.ID,
			CategoryName: ca.def.Name,
			ColorHex:     ca.def.ColorHex,
			Seconds:      ca.seconds,
			AppCount:     ca.count,
		})
	}
	sort.Slice(cats, func(i, j int) bool {
		return cats[i].Seconds > cats[j].Seconds
	})

	if videoSec > dayMediaSec {
		dayMediaSec = videoSec
	}
	totalAll := dayWallSec
	if totalAll <= 0 {
		totalAll = sumAllFg
	}
	if dayMediaSec > totalAll {
		totalAll = dayMediaSec
	}
	totalUser := totalAll
	if sumAllFg > sumUserFg {
		sysDiff := sumAllFg - sumUserFg
		if totalUser > sysDiff {
			totalUser -= sysDiff
		} else {
			totalUser = sumUserFg
		}
	}
	totalAllowed := sumAllowedFg
	if totalAll > 0 && totalAllowed > totalAll {
		totalAllowed = totalAll
	}
	if totalAllowed == 0 && dayMediaSec > 0 {
		for _, a := range apps {
			if a.IsMedia && a.AllowUpload {
				totalAllowed += a.Seconds
			}
		}
	}

	return DaySnapshotView{
		Date:                dateStr,
		TotalAllSeconds:     totalAll,
		TotalUserSeconds:    totalUser,
		TotalAllowedSeconds: totalAllowed,
		GameSeconds:         gameSec,
		MediaSeconds:        dayMediaSec,
		TotalLaunches:       totalLaunches,
		HourlySeconds:       hourly,
		Categories:          cats,
		Apps:                apps,
	}
}

// GetDaySnapshotView 按指定日期（YYYY-MM-DD）查询单日完整深度统计快照。
func GetDaySnapshotView(reqDate string) DaySnapshotView {
	cfg, _ := LoadConfig()
	target := strings.TrimSpace(reqDate)
	if target == "" {
		target = todayKey(time.Now())
	}

	monitorByProc := make(map[string]Game, len(cfg.Games))
	for _, g := range cfg.Games {
		if g.Process != "" {
			monitorByProc[strings.ToLower(strings.TrimSpace(g.Process))] = g
		}
	}

	usageMu.Lock()
	var dayCopy *DailyStoreDay
	if d, ok := usageStore.Days[target]; ok && d != nil {
		cp := *d
		cp.Apps = make(map[string]DailyAppRecord, len(d.Apps))
		for k, v := range d.Apps {
			cp.Apps[k] = v
		}
		dayCopy = &cp
	}
	usageMu.Unlock()

	return buildDaySnapshotFromDay(target, dayCopy, cfg, monitorByProc)
}

// GetUsageBundle 一次性返回概览页与统计页所需的近 N 天（默认 30 天）快照、日历有记录日期、分类表与近期游戏会话。
func GetUsageBundle(days int) UsageBundleView {
	if days <= 0 {
		days = 30
	}
	if days > 90 {
		days = 90
	}
	cfg, _ := LoadConfig()
	now := time.Now()
	todayStr := todayKey(now)

	monitorByProc := make(map[string]Game, len(cfg.Games))
	gameByID := make(map[string]Game, len(cfg.Games))
	for _, g := range cfg.Games {
		if g.ID != "" {
			gameByID[g.ID] = g
		}
		if g.Process != "" {
			monitorByProc[strings.ToLower(strings.TrimSpace(g.Process))] = g
		}
	}

	wantDates := make([]string, days)
	for i := 0; i < days; i++ {
		d := now.AddDate(0, 0, -(days - 1 - i))
		wantDates[i] = todayKey(d)
	}

	usageMu.Lock()
	recordedDates := make([]string, 0, len(usageStore.Days)+1)
	hasToday := false
	for d, day := range usageStore.Days {
		if day != nil && (day.TotalSeconds > 0 || len(day.Apps) > 0) {
			recordedDates = append(recordedDates, d)
			if d == todayStr {
				hasToday = true
			}
		}
	}
	if !hasToday {
		recordedDates = append(recordedDates, todayStr)
	}

	dayCopies := make(map[string]*DailyStoreDay, days)
	for _, dt := range wantDates {
		if d, ok := usageStore.Days[dt]; ok && d != nil {
			cp := *d
			cp.Apps = make(map[string]DailyAppRecord, len(d.Apps))
			for k, v := range d.Apps {
				cp.Apps[k] = v
			}
			dayCopies[dt] = &cp
		}
	}
	usageMu.Unlock()

	sort.Sort(sort.Reverse(sort.StringSlice(recordedDates)))

	recentSnaps := make([]DaySnapshotView, 0, days)
	var todaySnap DaySnapshotView
	appIcons := make(map[string]string, 48)
	dedupSnapIcons := func(snap *DaySnapshotView) {
		for i := range snap.Apps {
			ic := snap.Apps[i].Icon
			if ic == "" {
				continue
			}
			k := strings.ToLower(strings.TrimSpace(snap.Apps[i].ID))
			if k != "" {
				if _, exists := appIcons[k]; !exists {
					appIcons[k] = ic
				}
				snap.Apps[i].Icon = ""
			}
		}
	}
	for _, dt := range wantDates {
		snap := buildDaySnapshotFromDay(dt, dayCopies[dt], cfg, monitorByProc)
		dedupSnapIcons(&snap)
		recentSnaps = append(recentSnaps, snap)
		if dt == todayStr {
			todaySnap = snap
		}
	}

	// 读取最近 120 条 OLED 游戏会话（供单游戏详情弹窗展示游玩时间轴）
	sessionsMu.RLock()
	sessLen := len(sessions)
	sessStart := sessLen - 120
	if sessStart < 0 {
		sessStart = 0
	}
	rawSess := make([]SessionRecord, 0, sessLen-sessStart)
	for i := sessLen - 1; i >= sessStart; i-- {
		rawSess = append(rawSess, sessions[i])
	}
	sessionsMu.RUnlock()

	recentSessions := make([]GameSessionView, 0, len(rawSess))
	for _, s := range rawSess {
		gv := GameSessionView{
			GameID:  s.GameID,
			Process: s.Process,
			Display: s.Display,
			Start:   s.Start,
			End:     s.End,
			Dur:     s.Dur,
			Day:     s.Day,
		}
		if gm, ok := gameByID[s.GameID]; ok {
			gv.BlogName = gm.BlogName
			gv.Exe = gm.Exe
		} else if gm, ok := monitorByProc[strings.ToLower(s.Process)]; ok {
			gv.BlogName = gm.BlogName
			gv.Exe = gm.Exe
		}
		recentSessions = append(recentSessions, gv)
	}

	telemetryStatusMu.RLock()
	lastAt := lastTelemetryAt
	lastOK := lastTelemetryOK
	lastMsg := lastTelemetryMsg
	telemetryStatusMu.RUnlock()

	return UsageBundleView{
		Today:              todaySnap,
		RecentDays:         recentSnaps,
		AppIcons:           appIcons,
		RecordedDates:      recordedDates,
		Categories:         cfg.AllCategories(),
		RecentSessions:     recentSessions,
		UploadMode:         cfg.UploadMode,
		DailyUsageEnabled:  cfg.DailyUsageEnabled,
		DailyUploadEnabled: cfg.DailyUploadEnabled,
		TelemetryPaired:    cfg.TelemetryDeviceID != "" && cfg.TelemetrySecret != "",
		TelemetryDeviceID:  cfg.TelemetryDeviceID,
		BlogURL:            cfg.BlogURL,
		LastUploadAt:       lastAt,
		LastUploadOK:       lastOK,
		LastUploadMsg:      lastMsg,
	}
}

// GetDailyUsageView 兼容旧版单日统计视图。
func GetDailyUsageView(reqDate string) DailyUsageView {
	cfg, _ := LoadConfig()
	snap := GetDaySnapshotView(reqDate)

	usageMu.Lock()
	dates := make([]string, 0, len(usageStore.Days)+1)
	today := todayKey(time.Now())
	hasToday := false
	for d := range usageStore.Days {
		dates = append(dates, d)
		if d == today {
			hasToday = true
		}
	}
	usageMu.Unlock()
	if !hasToday {
		dates = append(dates, today)
	}
	sort.Sort(sort.Reverse(sort.StringSlice(dates)))

	apps := make([]DailyAppViewItem, 0, len(snap.Apps))
	for _, a := range snap.Apps {
		apps = append(apps, DailyAppViewItem{
			ID:          a.ID,
			Name:        a.Name,
			Process:     a.Process,
			Category:    a.CategoryID,
			Seconds:     a.Seconds,
			Icon:        a.Icon,
			IsMedia:     a.IsMedia,
			AllowUpload: a.AllowUpload,
		})
	}

	telemetryStatusMu.RLock()
	lastAt := lastTelemetryAt
	lastOK := lastTelemetryOK
	lastMsg := lastTelemetryMsg
	telemetryStatusMu.RUnlock()

	return DailyUsageView{
		Date:               snap.Date,
		AvailableDates:     dates,
		TotalSeconds:       snap.TotalAllSeconds,
		GameSeconds:        snap.GameSeconds,
		MediaSeconds:       snap.MediaSeconds,
		HourlySeconds:      snap.HourlySeconds,
		Apps:               apps,
		UploadMode:         cfg.UploadMode,
		DailyUsageEnabled:  cfg.DailyUsageEnabled,
		DailyUploadEnabled: cfg.DailyUploadEnabled,
		TelemetryPaired:    cfg.TelemetryDeviceID != "" && cfg.TelemetrySecret != "",
		TelemetryDeviceID:  cfg.TelemetryDeviceID,
		LastUploadAt:       lastAt,
		LastUploadOK:       lastOK,
		LastUploadMsg:      lastMsg,
	}
}

type telemetryUploadVideo struct {
	Title         string `json:"title"`
	Artist        string `json:"artist,omitempty"`
	Site          string `json:"site,omitempty"`
	Seconds       int64  `json:"seconds"`
	LastWatchedAt int64  `json:"lastWatchedAt,omitempty"`
}

type telemetryUploadApp struct {
	ID             string                 `json:"id"`
	Name           string                 `json:"name"`
	Category       string                 `json:"category"`
	CategoryColor  string                 `json:"categoryColor,omitempty"`
	CategoryManual bool                   `json:"categoryManual,omitempty"`
	Seconds        int64                  `json:"seconds"`
	Launches       int                    `json:"launches,omitempty"`
	IconBase64     string                 `json:"iconBase64,omitempty"`
	IsMedia        bool                   `json:"isMedia,omitempty"`
	Videos         []telemetryUploadVideo `json:"videos,omitempty"`
}

func truncateRunes(s string, maxLen int) string {
	s = strings.TrimSpace(strings.ReplaceAll(strings.ReplaceAll(s, "\r", " "), "\n", " "))
	r := []rune(s)
	if len(r) <= maxLen {
		return s
	}
	return strings.TrimSpace(string(r[:maxLen]))
}

func appendVideoWatchRecord(rec *DailyAppRecord, watching *NowWatching, deltaSec int64, nowMs int64) {
	if rec == nil || watching == nil || deltaSec <= 0 {
		return
	}
	title := truncateRunes(watching.Title, 140)
	if title == "" || strings.HasPrefix(title, "正在观看 ") {
		return
	}
	artist := truncateRunes(watching.Artist, 80)
	site := truncateRunes(watching.Site, 40)
	if rec.Videos == nil {
		rec.Videos = map[string]DailyVideoRecord{}
	}
	key := strings.ToLower(title)
	v := rec.Videos[key]
	v.Title = title
	if artist != "" {
		v.Artist = artist
	}
	if site != "" {
		v.Site = site
	}
	v.Seconds += deltaSec
	v.LastWatchedAt = nowMs
	rec.Videos[key] = v

	if len(rec.Videos) > 80 {
		var worstKey string
		var worstSec int64 = 1<<62 - 1
		var worstTs int64 = 1<<62 - 1
		for k, item := range rec.Videos {
			if k == key {
				continue
			}
			if item.Seconds < worstSec || (item.Seconds == worstSec && item.LastWatchedAt < worstTs) {
				worstKey = k
				worstSec = item.Seconds
				worstTs = item.LastWatchedAt
			}
		}
		if worstKey != "" {
			delete(rec.Videos, worstKey)
		}
	}
}

type telemetryUploadPayload struct {
	Date          string               `json:"date"`
	TotalSeconds  int64                `json:"totalSeconds"`
	MediaSeconds  int64                `json:"mediaSeconds"`
	UnlockCount   int                  `json:"unlockCount"`
	HourlySeconds []int64              `json:"hourlySeconds"`
	MergeMode     string               `json:"mergeMode"`
	Apps          []telemetryUploadApp `json:"apps"`
}

// UploadDailyUsageToBlog 用 HMAC-SHA256 + Timestamp + Nonce 签名向博客上报指定日期的允许上传程序数据。
func UploadDailyUsageToBlog(cfg Config, targetDate string) TelemetrySyncResult {
	return uploadDailyUsageInternal(cfg, targetDate, true)
}

func uploadDailyUsageInternal(cfg Config, targetDate string, allowMissingIconRetry bool) TelemetrySyncResult {
	start := time.Now()
	flushDailyUsageDisk()

	endpoint := cfg.BlogTelemetryURL()
	if endpoint == "" {
		return recordTelemetryResult(false, "请先填写博客地址", 0, 0)
	}
	if strings.TrimSpace(cfg.TelemetryDeviceID) == "" || strings.TrimSpace(cfg.TelemetrySecret) == "" {
		return recordTelemetryResult(false, "尚未配置每日记录设备凭证（请在博客后台复制一键配对码）", 0, 0)
	}

	if targetDate == "" {
		targetDate = todayKey(time.Now())
	}

	usageMu.Lock()
	day := usageStore.Days[targetDate]
	var records []DailyAppRecord
	var dayWallTotalSec int64
	hourly := make([]int64, 24)
	if day != nil {
		dayWallTotalSec = day.TotalSeconds
		for i := 0; i < 24; i++ {
			hourly[i] = day.HourlySeconds[i]
		}
		for _, r := range day.Apps {
			cp := r
			if len(r.Videos) > 0 {
				cp.Videos = make(map[string]DailyVideoRecord, len(r.Videos))
				for vk, vv := range r.Videos {
					cp.Videos[vk] = vv
				}
			}
			records = append(records, cp)
		}
	}
	usageMu.Unlock()

	var uploadApps []telemetryUploadApp
	var allowedForegroundSec int64
	var allowedMediaSec int64

	for _, r := range records {
		if r.Seconds <= 0 {
			continue
		}
		baseID := strings.ToLower(strings.TrimSpace(r.ID))
		baseProc := baseID
		if idx := strings.IndexByte(baseProc, '#'); idx > 0 {
			baseProc = baseProc[:idx]
		}

		name := r.Name
		if alias, ok := cfg.AppAliases[baseID]; ok && strings.TrimSpace(alias) != "" {
			name = strings.TrimSpace(alias)
		} else if alias, ok := cfg.AppAliases[baseProc]; ok && strings.TrimSpace(alias) != "" {
			name = strings.TrimSpace(alias)
		}

		cat, _, isManual := resolveAppCategoryDetail(baseID, name, &cfg, r.IsMedia)
		if !isManual && r.Category == "game" && cat.ID != "game" {
			for _, bc := range BuiltinCategories() {
				if bc.ID == "game" {
					cat = bc
					break
				}
			}
		}

		if !isRecordAllowedToUploadWithCat(baseID, cat, cfg) {
			continue
		}

		iconB64 := ""
		exePath := r.Exe
		if exePath == "" {
			for _, g := range cfg.Games {
				if strings.EqualFold(g.Process, baseProc) && g.Exe != "" {
					exePath = g.Exe
					break
				}
			}
		}
		if exePath != "" {
			uploadedIconsMu.Lock()
			alreadySent := uploadedIcons[strings.ToLower(r.ID)]
			uploadedIconsMu.Unlock()
			if !alreadySent {
				dataURL := iconDataURL(exePath)
				if len(dataURL) > 0 && len(dataURL) < 128000 {
					iconB64 = dataURL
				}
			}
		}

		if r.IsMedia || cat.ID == "video" {
			allowedMediaSec += r.Seconds
		}
		if !r.IsMedia {
			allowedForegroundSec += r.Seconds
		}

		var videosOut []telemetryUploadVideo
		if !cfg.HideVideoTitleOnBlog && len(r.Videos) > 0 {
			hasLong := false
			for _, v := range r.Videos {
				if v.Seconds >= 3 {
					hasLong = true
					break
				}
			}
			for _, v := range r.Videos {
				if v.Seconds <= 0 || strings.TrimSpace(v.Title) == "" {
					continue
				}
				if hasLong && v.Seconds < 2 {
					continue
				}
				videosOut = append(videosOut, telemetryUploadVideo{
					Title:         v.Title,
					Artist:        v.Artist,
					Site:          v.Site,
					Seconds:       v.Seconds,
					LastWatchedAt: v.LastWatchedAt,
				})
			}
			sort.Slice(videosOut, func(i, j int) bool {
				if videosOut[i].Seconds != videosOut[j].Seconds {
					return videosOut[i].Seconds > videosOut[j].Seconds
				}
				return videosOut[i].LastWatchedAt > videosOut[j].LastWatchedAt
			})
			if len(videosOut) > 60 {
				videosOut = videosOut[:60]
			}
		}

		wireCategory := cat.ID
		wireManual := isManual
		wireColor := ""
		if !cat.Builtin {
			wireCategory = cat.Name
			wireManual = true
			wireColor = cat.ColorHex
		} else if isManual {
			wireColor = cat.ColorHex
		}

		launches := r.Launches
		if launches <= 0 {
			launches = 1
		}

		uploadApps = append(uploadApps, telemetryUploadApp{
			ID:             r.ID,
			Name:           name,
			Category:       wireCategory,
			CategoryColor:  wireColor,
			CategoryManual: wireManual,
			Seconds:        r.Seconds,
			Launches:       launches,
			IconBase64:     iconB64,
			IsMedia:        r.IsMedia,
			Videos:         videosOut,
		})
	}

	sort.Slice(uploadApps, func(i, j int) bool {
		return uploadApps[i].Seconds > uploadApps[j].Seconds
	})

	uploadTotalSec := allowedForegroundSec
	if dayWallTotalSec > 0 && uploadTotalSec > dayWallTotalSec {
		uploadTotalSec = dayWallTotalSec
	}
	if uploadTotalSec == 0 && allowedMediaSec > 0 {
		uploadTotalSec = allowedMediaSec
	}

	payload := telemetryUploadPayload{
		Date:          targetDate,
		TotalSeconds:  uploadTotalSec,
		MediaSeconds:  allowedMediaSec,
		UnlockCount:   0,
		HourlySeconds: hourly,
		MergeMode:     "replace",
		Apps:          uploadApps,
	}

	rawBody, err := json.Marshal(payload)
	if err != nil {
		return recordTelemetryResult(false, "序列化失败: "+err.Error(), 0, 0)
	}

	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce := randomHexNonce(16)
	bodyHash := sha256.Sum256(rawBody)
	bodyHex := hex.EncodeToString(bodyHash[:])

	mac := hmac.New(sha256.New, []byte(strings.TrimSpace(cfg.TelemetrySecret)))
	mac.Write([]byte(ts + "." + nonce + "." + bodyHex))
	sig := hex.EncodeToString(mac.Sum(nil))

	req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(rawBody))
	if err != nil {
		return recordTelemetryResult(false, "请求地址无效: "+err.Error(), 0, 0)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "GameTime/"+appVersion)
	req.Header.Set("X-Device-Id", strings.TrimSpace(cfg.TelemetryDeviceID))
	req.Header.Set("X-Timestamp", ts)
	req.Header.Set("X-Nonce", nonce)
	req.Header.Set("X-Signature", sig)

	client := newWindowsAwareHTTPClient(14 * time.Second)
	resp, err := client.Do(req)
	latency := time.Since(start).Milliseconds()
	if err != nil {
		log.Printf("[telemetry] 上报失败: %v", err)
		return recordTelemetryResult(false, "网络请求失败: "+err.Error(), 0, latency)
	}
	defer resp.Body.Close()

	respBytes, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		msg := fmt.Sprintf("HTTP %d", resp.StatusCode)
		var errObj struct {
			Error string `json:"error"`
		}
		if json.Unmarshal(respBytes, &errObj) == nil && errObj.Error != "" {
			msg += ": " + errObj.Error
		}
		log.Printf("[telemetry] 服务端拒绝 (%s)", msg)
		return recordTelemetryResult(false, msg, 0, latency)
	}

	uploadedIconsMu.Lock()
	for _, a := range uploadApps {
		if a.IconBase64 != "" {
			uploadedIcons[strings.ToLower(a.ID)] = true
		}
	}
	uploadedIconsMu.Unlock()

	// 对接服务端 missingIconIds 反馈，若服务端缺失某些程序图标且本地可提取则清除已传标记并自动补传一次
	var respObj struct {
		MissingIconIds []string `json:"missingIconIds"`
	}
	if json.Unmarshal(respBytes, &respObj) == nil && len(respObj.MissingIconIds) > 0 {
		needRetry := false
		uploadedIconsMu.Lock()
		for _, mid := range respObj.MissingIconIds {
			low := strings.ToLower(strings.TrimSpace(mid))
			if uploadedIcons[low] {
				delete(uploadedIcons, low)
				needRetry = true
			}
		}
		uploadedIconsMu.Unlock()
		if allowMissingIconRetry && needRetry {
			return uploadDailyUsageInternal(cfg, targetDate, false)
		}
	}

	msg := fmt.Sprintf("已加密同步 %d 款程序（%dms）", len(uploadApps), latency)
	return recordTelemetryResult(true, msg, len(uploadApps), latency)
}

// SyncRecentDaysToBlog 一键补传最近 N 天（如近 7 天）的历史每日记录到博客。
func SyncRecentDaysToBlog(days int) TelemetrySyncResult {
	if days <= 0 {
		days = 7
	}
	if days > 30 {
		days = 30
	}
	cfg, err := LoadConfig()
	if err != nil {
		return TelemetrySyncResult{OK: false, Message: err.Error()}
	}
	start := time.Now()
	now := time.Now()
	syncedDays := 0
	totalApps := 0
	var lastErr string

	for i := days - 1; i >= 0; i-- {
		dt := todayKey(now.AddDate(0, 0, -i))
		if i < days-1 {
			usageMu.Lock()
			day := usageStore.Days[dt]
			hasData := day != nil && (day.TotalSeconds > 0 || len(day.Apps) > 0)
			usageMu.Unlock()
			if !hasData && dt != todayKey(now) {
				continue
			}
		}
		res := UploadDailyUsageToBlog(cfg, dt)
		if !res.OK {
			lastErr = fmt.Sprintf("%s: %s", dt, res.Message)
		} else {
			syncedDays++
			totalApps += res.SavedApps
		}
		if i > 0 {
			time.Sleep(180 * time.Millisecond)
		}
	}

	lat := time.Since(start).Milliseconds()
	if syncedDays == 0 && lastErr != "" {
		return recordTelemetryResult(false, "补传失败 · "+lastErr, 0, lat)
	}
	msg := fmt.Sprintf("已补传近 %d 天共 %d 天记录（%dms）", days, syncedDays, lat)
	return recordTelemetryResult(true, msg, totalApps, lat)
}

func recordTelemetryResult(ok bool, msg string, apps int, latency int64) TelemetrySyncResult {
	telemetryStatusMu.Lock()
	lastTelemetryAt = time.Now().Unix()
	lastTelemetryOK = ok
	lastTelemetryMsg = msg
	telemetryStatusMu.Unlock()
	return TelemetrySyncResult{
		OK:        ok,
		Message:   msg,
		SavedApps: apps,
		LatencyMS: latency,
	}
}

func randomHexNonce(nBytes int) string {
	b := make([]byte, nBytes)
	if _, err := rand.Read(b); err != nil {
		return fmt.Sprintf("%d", time.Now().UnixNano())
	}
	return hex.EncodeToString(b)
}
