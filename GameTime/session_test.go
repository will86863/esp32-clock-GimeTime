package main

import (
	"testing"
	"time"
)

// mkProc 构造一个测试用进程。
func mkProc(name, path string, pid uint32, created time.Time) ProcInfo {
	return ProcInfo{Name: name, Path: path, PID: pid, Created: created}
}

var base = time.Date(2026, 10, 27, 20, 0, 0, 0, time.Local)

// TestNormPath 路径归一化：大小写、斜杠方向、./.. 都应视为同一路径。
func TestNormPath(t *testing.T) {
	cases := [][2]string{
		{`D:\GAME\a\game.exe`, `d:/game/a/GAME.EXE`},
		{`D:\GAME\a\game.exe`, `D:\GAME\a\..\a\game.exe`},
		{`D:\GAME\a\game.exe`, `D:\GAME\a\.\game.exe`},
	}
	for _, c := range cases {
		if normPath(c[0]) != normPath(c[1]) {
			t.Fatalf("应当视为同一路径:\n %q -> %q\n %q -> %q",
				c[0], normPath(c[0]), c[1], normPath(c[1]))
		}
	}
	if normPath(`D:\a\game.exe`) == normPath(`D:\b\game.exe`) {
		t.Fatal("不同目录下的同名 exe 不能归一化成同一路径")
	}
}

// TestPickLatestDistinguishesSameEngine 同引擎不同游戏必须能区分开。
// 这是本次修复的核心场景：Rewrite Harvest 与 CLANNAD SS 都叫 SiglusEngine*.exe。
func TestPickLatestDistinguishesSameEngine(t *testing.T) {
	games := []Game{
		{ID: "rewrite", Process: "SiglusEngine_SteamEN.exe", Exe: `D:\Games\Rewrite\SiglusEngine_SteamEN.exe`, Display: "Rewrite"},
		{ID: "clannad", Process: "SiglusEngine_SteamEN.exe", Exe: `D:\Games\CLANNAD\SiglusEngine_SteamEN.exe`, Display: "CLANNAD"},
	}

	// 只有 CLANNAD 在跑
	procs := []ProcInfo{
		mkProc("SiglusEngine_SteamEN.exe", `D:\Games\CLANNAD\SiglusEngine_SteamEN.exe`, 200, base),
	}
	g, p := pickLatest(games, procs)
	if g == nil || g.ID != "clannad" {
		t.Fatalf("应当命中 clannad，实际 %+v", g)
	}
	if p.PID != 200 {
		t.Fatalf("进程应为 PID 200，实际 %d", p.PID)
	}

	// 两个都在跑：取启动时间更晚的那个（CLANNAD 更晚启动）
	procs = append(procs, mkProc("SiglusEngine_SteamEN.exe", `D:\Games\Rewrite\SiglusEngine_SteamEN.exe`, 100, base.Add(-time.Hour)))
	g, p = pickLatest(games, procs)
	if g == nil || g.ID != "clannad" {
		t.Fatalf("后启动的 clannad 应胜出，实际 %+v", g)
	}
	if p.PID != 200 {
		t.Fatalf("进程应为 PID 200，实际 %d", p.PID)
	}
}

// TestPickLatestPathBeatsName 路径命中时，不能因为名字相同就误配到别的游戏。
func TestPickLatestPathBeatsName(t *testing.T) {
	games := []Game{
		{ID: "a", Process: "game.exe", Exe: `D:\A\game.exe`, Display: "A"},
	}
	procs := []ProcInfo{
		// 同名 exe，但在别的目录 —— 不属于已添加的程序
		mkProc("game.exe", `D:\B\game.exe`, 300, base),
	}
	g, _ := pickLatest(games, procs)
	if g != nil {
		t.Fatalf("不同目录的同名 exe 不该命中，实际命中 %+v", g)
	}
}

// TestPickLatestFallbackByName 读不到路径时，唯一同名进程仍应命中。
func TestPickLatestFallbackByName(t *testing.T) {
	games := []Game{
		{ID: "x", Process: "EVER17PC.exe", Exe: `D:\GAME\Ever17\EVER17PC.exe`, Display: "EVER17"},
	}
	procs := []ProcInfo{
		// Path 为空 = 受保护进程，读不到路径
		mkProc("EVER17PC.exe", "", 400, base),
	}
	g, _ := pickLatest(games, procs)
	if g == nil || g.ID != "x" {
		t.Fatalf("拿不到路径时应按名字兜底命中 x，实际 %+v", g)
	}
}

// TestPickLatestNoMatch 没有匹配进程时返回 nil。
func TestPickLatestNoMatch(t *testing.T) {
	games := []Game{{ID: "x", Process: "game.exe", Exe: `D:\game.exe`}}
	procs := []ProcInfo{mkProc("other.exe", `D:\other.exe`, 500, base)}
	g, p := pickLatest(games, procs)
	if g != nil || p != nil {
		t.Fatalf("不应命中，实际 game=%+v proc=%+v", g, p)
	}
}

// TestPickLatestEmptyGames 空列表安全返回。
func TestPickLatestEmptyGames(t *testing.T) {
	if g, p := pickLatest(nil, nil); g != nil || p != nil {
		t.Fatal("空列表应返回 nil")
	}
}

// TestBuildMatcherPathKey 路径索引应与 exe 字段一致。
func TestBuildMatcherPathKey(t *testing.T) {
	games := []Game{{ID: "a", Process: "g.exe", Exe: `D:\X\g.exe`}}
	m := buildMatcher(games)
	if m.byPath[normPath(`d:/x/G.EXE`)] == nil {
		t.Fatal("路径索引缺失或归一化不一致")
	}
}

// TestFindRunningMonitoredGamesAndDedup 验证多游戏进程识别与会话按 (game_id, start) 去重。
func TestFindRunningMonitoredGamesAndDedup(t *testing.T) {
	games := []Game{
		{ID: "g1", Process: "LOOPERS.exe", Exe: `D:\Steam\LOOPERS\LOOPERS.exe`, Display: "LOOPERS"},
		{ID: "g2", Process: "EVER17.exe", Exe: `D:\Games\Ever17\EVER17.exe`, Display: "EVER17"},
	}
	procs := []ProcInfo{
		mkProc("LOOPERS.exe", `D:\Steam\LOOPERS\LOOPERS.exe`, 101, base),
		mkProc("LOOPERS.exe", `D:\Steam\LOOPERS\LOOPERS.exe`, 102, base.Add(time.Second)),
		mkProc("chrome.exe", `C:\Chrome\chrome.exe`, 201, base),
	}
	running := findRunningMonitoredGames(games, procs)
	if len(running) != 1 || running[0].ID != "g1" {
		t.Fatalf("应唯一命中 g1，实际 %+v", running)
	}

	deduped := dedupSessions([]SessionRecord{
		{GameID: "g1", Process: "LOOPERS.exe", Start: 1000, End: 2000, Dur: 1000, Day: "2026-12-24"},
		{GameID: "g1", Process: "LOOPERS.exe", Start: 1000, End: 4000, Dur: 3000, Day: "2026-12-24"},
		{GameID: "g1", Process: "LOOPERS.exe", Start: 5000, End: 5500, Dur: 500, Day: "2026-12-24"},
	})
	if len(deduped) != 2 || deduped[0].Dur != 3000 || deduped[1].Dur != 500 {
		t.Fatalf("去重结果不符: %+v", deduped)
	}
}

func TestReconcileSessionsIntoDailyUsage(t *testing.T) {
	sessionsMu.Lock()
	origSessions := sessions
	t0, _ := time.ParseInLocation("2006-01-02 15:04:05", "2026-12-24 13:01:58", time.Local)
	sessions = []SessionRecord{
		{GameID: "4fb1e78cf8dcad3e", Process: "LOOPERS.exe", Display: "LOOPERS", Start: t0.Unix(), End: t0.Unix() + 21452, Dur: 21452, Day: "2026-12-24"},
	}
	sessionsMu.Unlock()
	defer func() {
		sessionsMu.Lock()
		sessions = origSessions
		sessionsMu.Unlock()
	}()

	usageMu.Lock()
	origStore := usageStore
	usageStore = dailyUsageStoreFile{
		Days: map[string]*DailyStoreDay{
			"2026-12-24": {
				Date:         "2026-12-24",
				TotalSeconds: 20802,
				Apps: map[string]DailyAppRecord{
					"loopers.exe": {ID: "loopers.exe", Name: "LOOPERS", Category: "game", Seconds: 14090},
					"chrome.exe":  {ID: "chrome.exe", Name: "Google Chrome", Category: "browser", Seconds: 2105},
				},
			},
		},
	}
	usageMu.Unlock()
	defer func() {
		usageMu.Lock()
		usageStore = origStore
		usageMu.Unlock()
	}()

	changed := reconcileSessionsIntoDailyUsage()
	if len(changed) != 1 || changed[0] != "2026-12-24" {
		t.Fatalf("预期回填变更 2026-12-24，实际 %+v", changed)
	}
	day := usageStore.Days["2026-12-24"]
	if day.Apps["loopers.exe"].Seconds != 21452 {
		t.Fatalf("LOOPERS 时长应回填至 21452，实际 %d", day.Apps["loopers.exe"].Seconds)
	}
	if day.Apps["chrome.exe"].Seconds != 2105 {
		t.Fatalf("Chrome 时长应保持 2105，实际 %d", day.Apps["chrome.exe"].Seconds)
	}
	if day.TotalSeconds < 21452 {
		t.Fatalf("当日总时长应不少于 21452，实际 %d", day.TotalSeconds)
	}
	if day.Apps["loopers.exe"].Launches != 1 {
		t.Fatalf("LOOPERS 启动次数应回填为 1，实际 %d", day.Apps["loopers.exe"].Launches)
	}
	var sumAppHourly int64
	for _, h := range day.Apps["loopers.exe"].HourlySeconds {
		sumAppHourly += h
	}
	if sumAppHourly != 21452 {
		t.Fatalf("LOOPERS 单应用 24h 分时桶之和应为 21452，实际 %d", sumAppHourly)
	}
}

// TestLauncherSubtreeAndDirectBypass 验证手动添加启动器后：
// 1) 启动器退出、实际运行子目录 Binaries\Win64\*-Shipping.exe 时能精准命中；
// 2) 不通过原启动器（如通过 Locale Emulator / Steam / Mod 加载器直启游戏本体）也能精准命中；
// 3) 启动器与真实游戏同时在跑时，优先锁定真实游戏本体而非启动器壳；
// 4) 辅助崩溃收集进程（UnityCrashHandler / unins000）绝不误命中。
func TestLauncherSubtreeAndDirectBypass(t *testing.T) {
	games := []Game{
		{
			ID:       "wuwa",
			Process:  "launcher.exe",
			Exe:      `D:\GAME\Wuthering Waves\launcher.exe`,
			WatchDir: `D:\GAME\Wuthering Waves`,
			Display:  "WUWA",
			BlogName: "鸣潮",
		},
		{
			ID:       "other_game",
			Process:  "Launcher.exe",
			Exe:      `D:\GAME\AnotherTitle\Launcher.exe`,
			WatchDir: `D:\GAME\AnotherTitle`,
			Display:  "ANOTHER",
		},
	}

	// 场景 1：绕过原启动器，直接运行深层子目录的真实游戏主程序（launcher.exe 完全未运行）
	directProcs := []ProcInfo{
		mkProc("Client-Win64-Shipping.exe", `D:\GAME\Wuthering Waves\Wuthering Waves Game\Client\Binaries\Win64\Client-Win64-Shipping.exe`, 8801, base),
		mkProc("UnityCrashHandler64.exe", `D:\GAME\AnotherTitle\UnityCrashHandler64.exe`, 8802, base.Add(time.Minute)),
	}
	g, p := pickLatest(games, directProcs)
	if g == nil || g.ID != "wuwa" {
		t.Fatalf("不经原启动器直启子目录主程序应命中 wuwa，实际 %+v", g)
	}
	if p == nil || p.PID != 8801 {
		t.Fatalf("应锁定真实主程序 PID 8801（且排除另一目录 CrashHandler），实际 %+v", p)
	}

	// 场景 2：启动器仍在后台挂着（甚至启动时间晚 1 秒重绘），真实游戏本体也在跑 -> 必须优先锁定真实游戏本体
	bothProcs := []ProcInfo{
		mkProc("Client-Win64-Shipping.exe", `D:\GAME\Wuthering Waves\Wuthering Waves Game\Client\Binaries\Win64\Client-Win64-Shipping.exe`, 8801, base),
		mkProc("launcher.exe", `D:\GAME\Wuthering Waves\launcher.exe`, 8899, base.Add(5*time.Second)),
	}
	g2, p2 := pickLatest(games, bothProcs)
	if g2 == nil || g2.ID != "wuwa" || p2 == nil || p2.PID != 8801 {
		t.Fatalf("真实游戏本体应优先于启动器壳进程，实际 game=%+v proc=%+v", g2, p2)
	}
}

// TestCrossDirectoryParentPIDLauncherTracking 验证启动器与游戏本体位于完全不同目录时，
// 即使启动器拉起子进程后迅速退出，仍能通过 ParentPID 溯源识别真实游戏进程。
func TestCrossDirectoryParentPIDLauncherTracking(t *testing.T) {
	dir := t.TempDir()
	cfgMu.Lock()
	oldCfgPath := cfgPath
	cfgPath = dir + `\config.json`
	cfgMu.Unlock()
	defer func() {
		cfgMu.Lock()
		cfgPath = oldCfgPath
		cfgMu.Unlock()
	}()

	games := []Game{
		{
			ID:       "cross_g",
			Process:  "CustomLauncher.exe",
			Exe:      `C:\PlatformBox\CustomLauncher.exe`,
			WatchDir: "-", // 显式禁用目录通配，纯测跨目录父子派生
			Display:  "STARRAIL",
		},
	}
	_ = SaveConfig(Config{Games: games})

	// 第 1 秒：启动器 PID=4100 在运行
	launcherOnly := []ProcInfo{
		{Name: "CustomLauncher.exe", Path: `C:\PlatformBox\CustomLauncher.exe`, PID: 4100, Created: base},
	}
	g1, _ := pickLatest(games, launcherOnly)
	if g1 == nil || g1.ID != "cross_g" {
		t.Fatalf("启动器本身应先命中 cross_g，实际 %+v", g1)
	}

	// 第 3 秒：启动器 PID=4100 已退出，但它拉起的跨盘真实游戏 PID=5200 (ParentPID=4100) 正在运行
	childAfterLauncherExit := []ProcInfo{
		{Name: "StarRail.exe", Path: `E:\StandaloneGames\StarRail\StarRail.exe`, PID: 5200, ParentPID: 4100, Created: base.Add(2 * time.Second)},
	}
	g2, p2 := pickLatest(games, childAfterLauncherExit)
	if g2 == nil || g2.ID != "cross_g" || p2 == nil || p2.PID != 5200 {
		t.Fatalf("跨目录启动器退出后其派生的真实游戏子进程应继续命中 cross_g (PID 5200)，实际 game=%+v proc=%+v", g2, p2)
	}
}
