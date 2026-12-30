package main

import (
	"log"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ============================================================
// 会话状态机 + 四层防漏记智能匹配引擎（彻底解决「启动器与真实游戏进程分离 / 非原启动器直启」）
//
// 匹配优先级：
//   1. 精确路径命中：normPath(p.Path) 命中 Game.Exe 或 Game.AltExes（最高优，同引擎不同目录互不串味）；
//   2. 专属游戏目录子树命中（WatchDir）：当用户手动添加的是游戏目录下的 Launcher.exe / Start.exe /
//      Unreal 根引导壳，后续无论通过原启动器派生子目录 Binaries\Win64\*-Shipping.exe，还是绕过启动器
//      直接用 Locale Emulator / 翻译器 / Mod 加载器 / Steam 直启该游戏目录下的真实主程序，均自动命中；
//   3. 父子进程树派生追踪（ParentPID）+ 自动学习绑定：即便启动器与游戏本体跨目录（如独立平台启动器），
//      只要监控中的启动器进程（或 90 秒内刚退出的启动器 PID）拉起了非系统/非辅助子进程，立即接管计时并
//      自动写入 Game.AltExes，下次不经启动器直启也能直接命中；
//   4. 受保护进程名兜底 & Steam 注册表 RunningAppID 兜底（反作弊 EAC/BattlEye/ACE 锁死路径读取时生效）。
//
// 同一款游戏若同时存在「启动器壳进程」和「真实游戏本体进程」在跑，优先锁定真实游戏本体进程，
// 防止启动器先退出导致会话中断，也防止仅开着启动器未进游戏时误选壳进程。
// ============================================================

// activeSession 正在进行的会话。
type activeSession struct {
	GameID    string    // 对应 Game.ID
	Process   string    // 进程名（原始大小写）
	PID       uint32    // 进程 PID，用于识别「同一个游戏重启了」
	Start     time.Time // 会话起点 = 进程创建时间（唯一标识同一次进程启动）
	ActiveSec int64     // 实际累计运行秒数（完全对齐 Steam：进程运行即计入，剔除电脑休眠跳变）
}

// runningGameInst 正在运行的监控游戏实例（附带进程启动秒级时间戳，用于精确统计当日启动次数）。
type runningGameInst struct {
	Game        *Game
	Proc        *ProcInfo
	CreatedUnix int64
}

type watchDirEntry struct {
	prefix string // 归一化目录前缀，末尾带 `\`，如 `d:\game\wuthering waves\`
	game   *Game
}

// recentLauncherPID 记录最近运行过的启动器 PID（许多启动器拉起游戏后 1~5 秒即退出，保留 90 秒供子进程溯源）。
type recentLauncherRecord struct {
	gameID   string
	seenAt   time.Time
	launcher string
}

var (
	recentLaunchersMu sync.Mutex
	recentLaunchers   = map[uint32]recentLauncherRecord{}
)

func recordRecentLauncherPIDs(games []Game, procs []ProcInfo, now time.Time) {
	if len(games) == 0 || len(procs) == 0 {
		return
	}
	byExact := make(map[string]*Game, len(games)*2)
	for i := range games {
		g := &games[i]
		if k := normPath(g.Exe); k != "" {
			byExact[k] = g
		}
		for _, alt := range g.AltExes {
			if k := normPath(alt); k != "" {
				byExact[k] = g
			}
		}
	}

	recentLaunchersMu.Lock()
	defer recentLaunchersMu.Unlock()

	for pid, rec := range recentLaunchers {
		if now.Sub(rec.seenAt) > 90*time.Second {
			delete(recentLaunchers, pid)
		}
	}
	for i := range procs {
		p := &procs[i]
		if p.PID == 0 || p.Path == "" {
			continue
		}
		if g, ok := byExact[normPath(p.Path)]; ok {
			recentLaunchers[p.PID] = recentLauncherRecord{
				gameID:   g.ID,
				seenAt:   now,
				launcher: p.Path,
			}
		}
	}
}

// technicalSubdirNames 游戏主程序常见的内部子目录名：向上回溯以定位该游戏的专属安装根目录。
var technicalSubdirNames = map[string]bool{
	"binaries": true, "win64": true, "win32": true, "x64": true, "x86": true,
	"bin": true, "bin_x64": true, "bin64": true, "bin32": true,
	"game": true, "client": true, "release": true, "retail": true, "shipping": true,
	"data": true, "gamedata": true, "startdata": true,
}

// broadCollectionDirNames 绝不能当作单款游戏 WatchDir 的宽泛集合目录名。
var broadCollectionDirNames = map[string]bool{
	"windows": true, "system32": true, "syswow64": true,
	"program files": true, "program files (x86)": true, "programdata": true,
	"users": true, "appdata": true, "local": true, "roaming": true, "programs": true,
	"desktop": true, "downloads": true, "documents": true,
	"game": true, "games": true, "galgame": true, "galgames": true,
	"tool": true, "tools": true, "soft": true, "software": true,
	"steam": true, "steamlibrary": true, "steamapps": true, "common": true,
	"epic games": true, "xboxgames": true, "ubisoft": true, "wegame": true, "wegameapps": true,
	"hoyoplay": true, "riot games": true, "battle.net": true,
}

func isBroadSystemOrCollectionDir(dir string) bool {
	nd := normPath(dir)
	if nd == "" {
		return true
	}
	// 盘符根目录（如 "c:\" 或 "d:"）
	trimmed := strings.TrimRight(nd, `\`)
	if len(trimmed) <= 2 && strings.HasSuffix(trimmed, ":") {
		return true
	}
	// Windows 系统目录及用户配置根树一律不按目录通配
	if strings.HasPrefix(nd, `c:\windows\`) || nd == `c:\windows` {
		return true
	}
	if strings.Contains(nd, `\appdata\local\temp`) || strings.Contains(nd, `\windows\system32`) {
		return true
	}

	parts := strings.Split(trimmed, `\`)
	// 诸如 D:\GAME 或 C:\Tools 这类只有盘符+1级且名字属于宽泛分类的目录，禁止通配
	base := parts[len(parts)-1]
	if broadCollectionDirNames[base] {
		return true
	}
	// 共享多游戏平台启动器目录（其下含 games 子目录装多款不同游戏，如 D:\HoYoPlay）不能把平台根当作单游戏目录
	if len(parts) <= 2 && (strings.Contains(base, "launcher") || strings.Contains(base, "client")) {
		return true
	}
	return false
}

// inferStandaloneGameRoot 从某个 exe 路径推导该款游戏的专属安装根目录（不安全或过宽时返回 ""）。
func inferStandaloneGameRoot(exePath string) string {
	np := normPath(exePath)
	if np == "" {
		return ""
	}
	if strings.HasPrefix(np, `c:\windows\`) {
		return ""
	}

	// 1. 若位于 Steam 库 ...\steamapps\common\<GameFolder>\...，精确锁定 <GameFolder>
	const steamMarker = `\steamapps\common\`
	if idx := strings.Index(np, steamMarker); idx >= 0 {
		after := exePath[idx+len(steamMarker):]
		after = strings.TrimLeft(after, `\/`)
		if slash := strings.IndexAny(after, `\/`); slash > 0 {
			return filepath.Clean(exePath[:idx+len(steamMarker)] + after[:slash])
		}
		return filepath.Dir(exePath)
	}

	// 2. 若位于 HoYoPlay 等 ...\games\<GameFolder>\...，精确锁定 <GameFolder>
	const subGamesMarker = `\games\`
	if idx := strings.Index(np, subGamesMarker); idx > 2 {
		after := exePath[idx+len(subGamesMarker):]
		after = strings.TrimLeft(after, `\/`)
		if slash := strings.IndexAny(after, `\/`); slash > 0 {
			cand := filepath.Clean(exePath[:idx+len(subGamesMarker)] + after[:slash])
			if !isBroadSystemOrCollectionDir(cand) {
				return cand
			}
		}
	}

	// 3. 常规独立目录：若 exe 在 Binaries\Win64 或 StartData\GameData\data 等技术子目录内，向上回退到游戏包根目录
	dir := filepath.Clean(filepath.Dir(exePath))
	for step := 0; step < 4; step++ {
		base := strings.ToLower(filepath.Base(dir))
		if !technicalSubdirNames[base] {
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir || isBroadSystemOrCollectionDir(parent) {
			break
		}
		dir = parent
	}

	if isBroadSystemOrCollectionDir(dir) {
		return ""
	}
	return dir
}

// inferSafeGameWatchDir 在全局监控列表上下文中推导安全的专属监控目录：
// 若两款不同的已添加游戏共享同一个文件夹（例如同一个合集包里的两部不同作品），自动关闭该共享目录通配，退回精确路径匹配。
func inferSafeGameWatchDir(exePath string, allGames []Game, selfID string) string {
	cand := inferStandaloneGameRoot(exePath)
	if cand == "" {
		return ""
	}
	nc := normPath(cand)
	prefix := strings.TrimRight(nc, `\`) + `\`
	for _, other := range allGames {
		if other.ID == selfID || other.Exe == "" {
			continue
		}
		onp := normPath(other.Exe)
		if onp == "" || onp == normPath(exePath) {
			continue
		}
		// 若另一款不同游戏也落在这个目录下，则该目录是合集目录，不能独占通配
		if strings.HasPrefix(onp, prefix) {
			return ""
		}
	}
	return cand
}

// matcher 已添加程序的匹配索引，每轮按当前配置重建。
type matcher struct {
	byPath      map[string]*Game // normPath(Exe / AltExes) → Game
	byName      map[string][]*Game
	byID        map[string]*Game
	byAppID     map[string]*Game
	watchDirs   []watchDirEntry // 按目录前缀从深到浅排序（最深子目录优先）
	parentGraph map[uint32]uint32
}

// buildMatcher 建立匹配索引。
func buildMatcher(games []Game) *matcher {
	return buildMatcherWithProcs(games, nil)
}

func buildMatcherWithProcs(games []Game, procs []ProcInfo) *matcher {
	m := &matcher{
		byPath:  make(map[string]*Game, len(games)*2),
		byName:  make(map[string][]*Game, len(games)),
		byID:    make(map[string]*Game, len(games)),
		byAppID: make(map[string]*Game, len(games)),
	}

	var dirs []watchDirEntry
	for i := range games {
		g := &games[i]
		if g.ID != "" {
			m.byID[g.ID] = g
		}
		if g.AppID != "" {
			m.byAppID[g.AppID] = g
		}
		if k := normPath(g.Exe); k != "" {
			m.byPath[k] = g
		}
		for _, alt := range g.AltExes {
			if k := normPath(alt); k != "" {
				if _, exists := m.byPath[k]; !exists {
					m.byPath[k] = g
				}
			}
		}
		if k := normProcess(g.Process); k != "" {
			m.byName[k] = append(m.byName[k], g)
		}
		for _, alt := range g.AltExes {
			if k := normProcess(filepath.Base(alt)); k != "" {
				m.byName[k] = appendUniqueGamePtr(m.byName[k], g)
			}
		}

		wd := strings.TrimSpace(g.WatchDir)
		if wd == "" && g.Exe != "" {
			wd = inferSafeGameWatchDir(g.Exe, games, g.ID)
		}
		if wd != "" && wd != "-" && !isBroadSystemOrCollectionDir(wd) {
			nwd := strings.TrimRight(normPath(wd), `\`)
			if nwd != "" {
				dirs = append(dirs, watchDirEntry{
					prefix: nwd + `\`,
					game:   g,
				})
			}
		}
	}

	// 目录越深越具体，排在前面优先命中
	sort.SliceStable(dirs, func(i, j int) bool {
		return len(dirs[i].prefix) > len(dirs[j].prefix)
	})
	m.watchDirs = dirs

	if len(procs) > 0 {
		pg := make(map[uint32]uint32, len(procs))
		for i := range procs {
			if procs[i].PID != 0 && procs[i].ParentPID != 0 {
				pg[procs[i].PID] = procs[i].ParentPID
			}
		}
		m.parentGraph = pg
	}
	return m
}

func appendUniqueGamePtr(slice []*Game, target *Game) []*Game {
	for _, item := range slice {
		if item == target || (item != nil && target != nil && item.ID == target.ID) {
			return slice
		}
	}
	return append(slice, target)
}

// matchWithQuality 返回匹配的 Game、匹配质量等级（3=精确主程序, 2=目录/父子派生真实主程序, 1=启动器壳进程）以及是否属于跨目录父子派生的新进程。
func (m *matcher) matchWithQuality(p *ProcInfo) (g *Game, quality int, learnedChild bool) {
	if p == nil {
		return nil, 0, false
	}

	if k := normPath(p.Path); k != "" {
		// 1. 精确路径命中（Exe 或 AltExes）
		if hit, ok := m.byPath[k]; ok {
			if isLikelyLauncherExe(p.Path, 0) {
				return hit, 1, false
			}
			return hit, 3, false
		}

		// 辅助/崩溃收集/安装组件进程绝不作为目录通配或子进程命中
		if isAuxiliaryNoiseExe(p.Path) || strings.HasPrefix(k, `c:\windows\`) {
			return nil, 0, false
		}

		// 2. 游戏专属目录子树命中（解决启动器/Mod加载器/Locale Emulator/直接点子目录本体启动）
		for _, wd := range m.watchDirs {
			if strings.HasPrefix(k, wd.prefix) {
				if isLikelyLauncherExe(p.Path, 0) {
					return wd.game, 1, false
				}
				return wd.game, 2, false
			}
		}

		// 3. 父子进程树派生追踪（跨目录启动器拉起真实游戏，含 90 秒内已退出的启动器 PID）
		if p.ParentPID != 0 && !isBrowserMediaApp(p.Name) {
			if parentGame := m.findAncestorLauncherGame(p.ParentPID); parentGame != nil {
				if isLikelyLauncherExe(p.Path, 0) {
					return parentGame, 1, false
				}
				return parentGame, 2, true
			}
		}

		return nil, 0, false
	}

	// 4. 读不到完整路径（如 EAC / BattlEye / ACE 内核反作弊保护进程）：按进程名匹配
	candidates := m.byName[normProcess(p.Name)]
	switch len(candidates) {
	case 0:
		return nil, 0, false
	case 1:
		return candidates[0], 2, false
	default:
		logPathMiss(p, candidates)
		return candidates[0], 2, false
	}
}

func (m *matcher) findAncestorLauncherGame(startParentPID uint32) *Game {
	recentLaunchersMu.Lock()
	defer recentLaunchersMu.Unlock()

	cur := startParentPID
	for depth := 0; depth < 3 && cur != 0; depth++ {
		if rec, ok := recentLaunchers[cur]; ok {
			if g := m.byID[rec.gameID]; g != nil {
				return g
			}
		}
		if m.parentGraph == nil {
			break
		}
		next := m.parentGraph[cur]
		if next == cur {
			break
		}
		cur = next
	}
	return nil
}

// match 判断一个进程属于哪个已添加程序。
func (m *matcher) match(p *ProcInfo) *Game {
	g, _, _ := m.matchWithQuality(p)
	return g
}

// autoBindLearnedGameExe 当检测到启动器跨目录拉起了真实游戏主程序时，自动将该 exe 记入 Game.AltExes，
// 确保用户下次不经启动器直接运行该游戏也能 100% 识别。
func autoBindLearnedGameExe(gameID, childExePath string) {
	if gameID == "" || childExePath == "" || isAuxiliaryNoiseExe(childExePath) || isLikelyLauncherExe(childExePath, 0) {
		return
	}
	nc := normPath(childExePath)
	if nc == "" || strings.HasPrefix(nc, `c:\windows\`) {
		return
	}
	cfg, err := LoadConfig()
	if err != nil {
		return
	}
	changed := false
	for i := range cfg.Games {
		g := &cfg.Games[i]
		if g.ID != gameID {
			continue
		}
		if normPath(g.Exe) == nc {
			return
		}
		for _, alt := range g.AltExes {
			if normPath(alt) == nc {
				return
			}
		}
		g.AltExes = append(g.AltExes, childExePath)
		// 若原 Exe 自身是个启动器且尚未绑定有效游戏本体目录，同步补齐真实游戏目录
		if isLikelyLauncherExe(g.Exe, 0) {
			if wd := inferSafeGameWatchDir(childExePath, cfg.Games, g.ID); wd != "" {
				g.WatchDir = wd
			}
		}
		changed = true
		log.Printf("[launcher-learn] 已为「%s」自动学习并绑定真实游戏进程: %s", g.BlogNameOrDisplay(), childExePath)
		break
	}
	if changed {
		_ = SaveConfig(cfg)
	}
}

func (g Game) BlogNameOrDisplay() string {
	if strings.TrimSpace(g.BlogName) != "" {
		return strings.TrimSpace(g.BlogName)
	}
	return g.Display
}

// pickLatest 从进程表里挑出当前正在运行的最优匹配程序：
//   - 匹配质量等级高者优先：3（精确命中非启动器主程序） > 2（目录子树/父子派生真实主程序） > 1（启动器壳进程）；
//   - 同等级下按「创建时间最晚」优先（方案 A）。
func pickLatest(games []Game, procs []ProcInfo) (*Game, *ProcInfo) {
	if len(games) == 0 {
		return nil, nil
	}
	now := time.Now()
	recordRecentLauncherPIDs(games, procs, now)
	m := buildMatcherWithProcs(games, procs)

	var bestGame *Game
	var bestProc *ProcInfo
	bestQuality := 0

	for i := range procs {
		p := &procs[i]
		g, q, learned := m.matchWithQuality(p)
		if g == nil {
			continue
		}
		if learned && p.Path != "" {
			go autoBindLearnedGameExe(g.ID, p.Path)
		}
		if bestProc == nil {
			bestGame, bestProc, bestQuality = g, p, q
			continue
		}
		if q != bestQuality {
			if q > bestQuality {
				bestGame, bestProc, bestQuality = g, p, q
			}
			continue
		}
		if p.Created.After(bestProc.Created) {
			bestGame, bestProc, bestQuality = g, p, q
		}
	}

	// Steam 注册表 RunningAppID 兜底（针对反作弊彻底隐藏路径且进程名与配置不一致的 Steam 游戏）
	if bestGame == nil && len(procs) > 0 {
		if runAppID := RunningAppID(); runAppID != "" {
			if sg := m.byAppID[runAppID]; sg != nil {
				bestGame = sg
				bestProc = &ProcInfo{
					Name:    sg.Process,
					Path:    sg.Exe,
					PID:     1,
					Created: now,
				}
			}
		}
	}

	return bestGame, bestProc
}

// findRunningMonitoredGames 返回当前所有正在运行中的已监控游戏（去重，供每日记录按进程时间对齐 Steam）。
func findRunningMonitoredGames(games []Game, procs []ProcInfo) []*Game {
	insts := findRunningMonitoredGameInstances(games, procs)
	if len(insts) == 0 {
		return nil
	}
	out := make([]*Game, 0, len(insts))
	for _, it := range insts {
		out = append(out, it.Game)
	}
	return out
}

func findRunningMonitoredGameInstances(games []Game, procs []ProcInfo) []runningGameInst {
	if len(games) == 0 {
		return nil
	}
	now := time.Now()
	if len(procs) > 0 {
		recordRecentLauncherPIDs(games, procs, now)
	}
	m := buildMatcherWithProcs(games, procs)

	type bestPerGame struct {
		inst   runningGameInst
		isReal bool
	}
	picked := make(map[string]bestPerGame, len(games))
	var order []string

	for i := range procs {
		p := &procs[i]
		g, q, learned := m.matchWithQuality(p)
		if g == nil {
			continue
		}
		if learned && p.Path != "" {
			go autoBindLearnedGameExe(g.ID, p.Path)
		}
		var createdUnix int64
		if !p.Created.IsZero() {
			createdUnix = p.Created.Unix()
		}
		isReal := q >= 2
		prev, exists := picked[g.ID]
		if !exists {
			order = append(order, g.ID)
			picked[g.ID] = bestPerGame{
				inst:   runningGameInst{Game: g, Proc: p, CreatedUnix: createdUnix},
				isReal: isReal,
			}
		} else if isReal && !prev.isReal {
			// 若同一游戏既有启动器又有真实游戏主程序在跑，以真实游戏主程序的 PID/Created 为准
			picked[g.ID] = bestPerGame{
				inst:   runningGameInst{Game: g, Proc: p, CreatedUnix: createdUnix},
				isReal: true,
			}
		}
	}

	// Steam RunningAppID 兜底
	if len(procs) > 0 {
		if runAppID := RunningAppID(); runAppID != "" {
			if sg := m.byAppID[runAppID]; sg != nil {
				if _, exists := picked[sg.ID]; !exists {
					order = append(order, sg.ID)
					picked[sg.ID] = bestPerGame{
						inst:   runningGameInst{Game: sg, CreatedUnix: 0},
						isReal: true,
					}
				}
			}
		}
	}

	out := make([]runningGameInst, 0, len(order))
	for _, id := range order {
		out = append(out, picked[id].inst)
	}
	return out
}

// sessionUp 返回本次会话已累计的有效秒数（与每日记录游戏时长同源，不含系统休眠跨度）。
func sessionUp(s *activeSession, _ time.Time) int64 {
	if s == nil || s.ActiveSec < 0 {
		return 0
	}
	return s.ActiveSec
}
