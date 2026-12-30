package main

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"
)

// ============================================================
// 会话统计
//
// 存储：%APPDATA%\GameTime\sessions.jsonl，每行一条会话记录（追加写）。
// 为什么用 JSONL 而不是数据库：零依赖、追加即持久、崩溃最多丢最后一行，
// 10k 条会话约 1MB，对单机统计完全够用。
// ============================================================

// SessionRecord 一条已完成的会话。
type SessionRecord struct {
	GameID  string `json:"game_id"`  // 关联 Game.ID
	Process string `json:"process"`  // 进程名
	Display string `json:"display"`  // 当时的显示名（改名后历史仍可读）
	Start   int64  `json:"start"`    // unix 秒
	End     int64  `json:"end"`      // unix 秒
	Dur     int64  `json:"dur"`      // 秒
	Day     string `json:"day"`      // 本地日期 YYYY-MM-DD
}

// activeSnapshot 落盘用的「进行中会话」快照。
// 作用：程序被强杀或重启后，若游戏仍在运行则无缝续接 ActiveSec；若已退出则补记完整会话。
type activeSnapshot struct {
	GameID    string `json:"game_id"`
	Process   string `json:"process"`
	Display   string `json:"display"`
	Start     int64  `json:"start"`
	ActiveSec int64  `json:"active_sec,omitempty"`
}

var (
	storeMu     sync.Mutex
	sessionsMu  sync.RWMutex
	sessions    []SessionRecord // 内存缓存，避免每次统计都读盘
	sessionsOK  bool
	sessionsPth string
	activePth   string
)

func initStats() {
	dir := appDataDir()
	sessionsPth = filepath.Join(dir, "sessions.jsonl")
	activePth = filepath.Join(dir, "session_active.json")
	recoverOrphanSession()
	_ = loadSessions()
}

func sessionDedupKey(r SessionRecord) string {
	k := r.GameID
	if k == "" {
		k = r.Process
	}
	return k
}

// dedupSessions 按 (game_id/process, start) 去重，保留同一次进程会话中时长最长的一条，
// 防止软件在游戏运行期间重启时重复累计同一进程会话。
func dedupSessions(raw []SessionRecord) []SessionRecord {
	if len(raw) <= 1 {
		return raw
	}
	type kpair struct {
		key   string
		start int64
	}
	idxByKey := make(map[kpair]int, len(raw))
	out := make([]SessionRecord, 0, len(raw))
	for _, r := range raw {
		kp := kpair{key: sessionDedupKey(r), start: r.Start}
		if prevIdx, ok := idxByKey[kp]; ok {
			if r.Dur >= out[prevIdx].Dur {
				out[prevIdx] = r
			}
			continue
		}
		idxByKey[kp] = len(out)
		out = append(out, r)
	}
	return out
}

// loadSessions 全量读入内存。
func loadSessions() error {
	f, err := os.Open(sessionsPth)
	if err != nil {
		if os.IsNotExist(err) {
			sessionsMu.Lock()
			sessions = nil
			sessionsOK = true
			sessionsMu.Unlock()
			return nil
		}
		return err
	}
	defer f.Close()

	out := make([]SessionRecord, 0, 512)
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	first := true
	for sc.Scan() {
		line := sc.Bytes()
		if first {
			line = stripBOM(line)
			first = false
		}
		if len(line) == 0 {
			continue
		}
		var r SessionRecord
		if json.Unmarshal(line, &r) != nil {
			continue // 坏行跳过，不影响其它记录
		}
		out = append(out, r)
	}
	out = dedupSessions(out)
	sessionsMu.Lock()
	sessions = out
	sessionsOK = true
	sessionsMu.Unlock()
	return sc.Err()
}

// appendSession 追加一条会话记录（内存 + 磁盘）。
func appendSession(r SessionRecord) {
	if r.Dur <= 0 {
		return // 不记录 0 秒会话（用户要求：不记录空闲时间）
	}
	if r.Day == "" {
		r.Day = todayKey(time.Unix(r.Start, 0))
	}

	sessionsMu.Lock()
	updated := false
	rk := sessionDedupKey(r)
	for i := len(sessions) - 1; i >= 0; i-- {
		if sessions[i].Start == r.Start && sessionDedupKey(sessions[i]) == rk {
			if r.Dur >= sessions[i].Dur {
				sessions[i] = r
			}
			updated = true
			break
		}
	}
	if !updated {
		sessions = append(sessions, r)
	}
	sessionsMu.Unlock()

	storeMu.Lock()
	defer storeMu.Unlock()
	f, err := os.OpenFile(sessionsPth, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return
	}
	defer f.Close()
	if b, err := json.Marshal(r); err == nil {
		_, _ = f.Write(append(b, '\n'))
	}
}

// writeActive 记录当前进行中的会话快照（每轮监控更新一次）。
func writeActive(s *activeSnapshot) {
	storeMu.Lock()
	defer storeMu.Unlock()
	if s == nil {
		_ = os.Remove(activePth)
		return
	}
	b, err := json.Marshal(s)
	if err != nil {
		return
	}
	_ = os.WriteFile(activePth, b, 0o644)
}

// loadActiveSnapshot 读取当前落盘的进行中会话快照（不删除）。
func loadActiveSnapshot() *activeSnapshot {
	storeMu.Lock()
	defer storeMu.Unlock()
	if activePth == "" {
		return nil
	}
	data, err := os.ReadFile(activePth)
	if err != nil {
		return nil
	}
	var s activeSnapshot
	if json.Unmarshal(data, &s) != nil || s.Start <= 0 {
		return nil
	}
	return &s
}

// recoverOrphanSession 处理上次异常退出留下的进行中会话。
//
// 若快照对应的游戏进程此刻仍在运行（同 GameID + 同 Start），不提前结单，
// 保留 session_active.json 交由监控循环无缝续接 ActiveSec；
// 仅当进程已退出时，优先使用落盘的 ActiveSec 补记一条完整会话。
func recoverOrphanSession() {
	data, err := os.ReadFile(activePth)
	if err != nil {
		return
	}
	var s activeSnapshot
	if json.Unmarshal(data, &s) != nil || s.Start <= 0 {
		_ = os.Remove(activePth)
		return
	}

	// 检查该进程此刻是否仍在运行：若仍在跑则保留快照供 monitor 无缝续接
	if cfg, err := LoadConfig(); err == nil {
		if procs, err2 := listProcesses(); err2 == nil {
			m := buildMatcher(cfg.Games)
			for i := range procs {
				g := m.match(&procs[i])
				if g != nil && g.ID == s.GameID && procs[i].Created.Unix() == s.Start {
					return
				}
			}
		}
	}

	now := time.Now().Unix()
	dur := s.ActiveSec
	if dur <= 0 {
		dur = now - s.Start
	}
	// 上限 24 小时，防止时钟错乱产生荒谬数据
	if dur > 0 && dur <= 24*3600 {
		appendSession(SessionRecord{
			GameID:  s.GameID,
			Process: s.Process,
			Display: s.Display,
			Start:   s.Start,
			End:     s.Start + dur,
			Dur:     dur,
			Day:     todayKey(time.Unix(s.Start, 0)),
		})
	}
	_ = os.Remove(activePth)
}

// ============================================================
// 聚合查询（供前端图表）
// ============================================================

// DayTotal 某一天的合计。
type DayTotal struct {
	Day   string `json:"day"`
	Total int64  `json:"total"`
}

// GameTotal 某个程序的合计。
type GameTotal struct {
	GameID   string `json:"game_id"`
	Display  string `json:"display"`
	BlogName string `json:"blog_name,omitempty"`
	Process  string `json:"process"`
	Icon     string `json:"icon,omitempty"`
	Total    int64  `json:"total"`
	Runs     int    `json:"runs"`
}

// StatsResult 统计页需要的全部数据。
type StatsResult struct {
	TodayTotal int64       `json:"today_total"`
	Today      []GameTotal `json:"today"`      // 今日按程序分组
	Days       []DayTotal  `json:"days"`       // 近 N 天合计
	Recent     []SessionRecord `json:"recent"` // 最近会话
}

// QueryStats 返回统计页数据。days 为折线图天数（7/30）。
func QueryStats(days int) StatsResult {
	if days <= 0 {
		days = 7
	}
	sessionsMu.RLock()
	all := make([]SessionRecord, len(sessions))
	copy(all, sessions)
	sessionsMu.RUnlock()

	now := time.Now()
	today := todayKey(now)

	res := StatsResult{Today: []GameTotal{}, Days: []DayTotal{}, Recent: []SessionRecord{}}

	cfg, _ := LoadConfig()
	gameMetaByID := map[string]Game{}
	gameMetaByProc := map[string]Game{}
	for _, g := range cfg.Games {
		gameMetaByID[g.ID] = g
		if g.Process != "" {
			gameMetaByProc[g.Process] = g
		}
	}

	// 今日按程序聚合
	byGame := map[string]*GameTotal{}
	for _, s := range all {
		if s.Day != today {
			continue
		}
		key := s.GameID
		if key == "" {
			key = s.Process
		}
		gt, ok := byGame[key]
		if !ok {
			gt = &GameTotal{GameID: s.GameID, Display: s.Display, Process: s.Process}
			if gm, hit := gameMetaByID[s.GameID]; hit {
				gt.BlogName = gm.BlogName
				gt.Icon = iconDataURL(gm.Exe)
			} else if gm, hit := gameMetaByProc[s.Process]; hit {
				gt.BlogName = gm.BlogName
				gt.Icon = iconDataURL(gm.Exe)
			}
			byGame[key] = gt
		}
		gt.Total += s.Dur
		gt.Runs++
		res.TodayTotal += s.Dur
	}
	for _, gt := range byGame {
		res.Today = append(res.Today, *gt)
	}
	sort.Slice(res.Today, func(i, j int) bool {
		if res.Today[i].Total != res.Today[j].Total {
			return res.Today[i].Total > res.Today[j].Total
		}
		return res.Today[i].Display < res.Today[j].Display
	})

	// 近 N 天合计（补齐空缺日，折线才有连续横轴）
	dayMap := map[string]int64{}
	for _, s := range all {
		dayMap[s.Day] += s.Dur
	}
	for i := days - 1; i >= 0; i-- {
		d := now.AddDate(0, 0, -i)
		k := todayKey(d)
		res.Days = append(res.Days, DayTotal{Day: k, Total: dayMap[k]})
	}

	// 最近 50 条会话（倒序）
	start := len(all) - 50
	if start < 0 {
		start = 0
	}
	for i := len(all) - 1; i >= start; i-- {
		res.Recent = append(res.Recent, all[i])
	}

	return res
}

// TodayTotalSeconds 返回今日已添加程序的合计秒数（发给 ESP32 的 today 字段）。
func TodayTotalSeconds() int64 {
	return TodayTotalExcluding("", "", 0)
}

// TodayTotalExcluding 返回今日已添加程序的合计秒数，同时排除正在运行中的同一次进程会话（避免与实时 up 重复累加）。
func TodayTotalExcluding(excludeGameID, excludeProcess string, excludeStart int64) int64 {
	sessionsMu.RLock()
	defer sessionsMu.RUnlock()
	today := todayKey(time.Now())
	exKey := excludeGameID
	if exKey == "" {
		exKey = excludeProcess
	}
	var sum int64
	for _, s := range sessions {
		if s.Day != today {
			continue
		}
		if excludeStart > 0 && s.Start == excludeStart && sessionDedupKey(s) == exKey {
			continue
		}
		sum += s.Dur
	}
	return sum
}
