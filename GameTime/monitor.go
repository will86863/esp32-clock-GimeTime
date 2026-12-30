package main

import (
	"log"
	"sync"
	"time"
)

// ============================================================
// 监控主循环
// ============================================================

var (
	monitorMu      sync.Mutex
	monitorStop    chan struct{}
	monitorDone    chan struct{}
	monitorRunning bool
)

type monitorState struct {
	sender         *udpSender
	blog           *blogSyncer
	active         *activeSession
	lastCfg        Config
	lastSteamScan  time.Time
	lastTickAt     time.Time
	lastActiveSave time.Time
}

func StartMonitor() {
	monitorMu.Lock()
	if monitorRunning {
		monitorMu.Unlock()
		return
	}
	monitorStop = make(chan struct{})
	monitorDone = make(chan struct{})
	monitorRunning = true
	stop, done := monitorStop, monitorDone
	monitorMu.Unlock()

	startBrowserMediaBridge()

	go func() {
		defer close(done)
		runMonitor(stop)
		monitorMu.Lock()
		monitorRunning = false
		monitorMu.Unlock()
	}()
}

func StopMonitor() {
	monitorMu.Lock()
	stop, done, running := monitorStop, monitorDone, monitorRunning
	monitorMu.Unlock()
	if !running {
		return
	}
	close(stop)
	<-done
}

func runMonitor(stop <-chan struct{}) {
	st := &monitorState{
		sender: newUDPSender(),
		blog:   newBlogSyncer(),
	}
	defer func() {
		flushDailyUsageDisk()
		if st.lastCfg.DailyUploadEnabled && st.lastCfg.TelemetryDeviceID != "" && st.lastCfg.TelemetrySecret != "" {
			_ = UploadDailyUsageToBlog(st.lastCfg, todayKey(time.Now()))
		}
	}()
	defer st.blog.Close()
	defer st.sender.Close()
	defer st.finishActive()

	log.Printf("[monitor] 已启动")
	for {
		cfg, err := LoadConfig()
		if err != nil {
			log.Printf("[monitor] 读配置失败: %v", err)
			cfg = defaultConfig()
		}

		// 若开启自动添加本机 Steam 游戏，启动时及每 5 分钟静默扫描一次
		if cfg.AutoAddSteam && (st.lastSteamScan.IsZero() || time.Since(st.lastSteamScan) >= 5*time.Minute) {
			st.lastSteamScan = time.Now()
			if added := AutoSyncLocalSteamGames(); added > 0 {
				log.Printf("[steam] 自动发现并加入了 %d 款新安装的本机 Steam 游戏", added)
				if updatedCfg, e2 := LoadConfig(); e2 == nil {
					cfg = updatedCfg
				}
			}
		}

		st.lastCfg = cfg
		st.tick(cfg)

		interval := time.Duration(cfg.IntervalSec) * time.Second
		if interval < time.Second {
			interval = time.Second
		}
		select {
		case <-stop:
			log.Printf("[monitor] 已停止")
			return
		case <-time.After(interval):
		}
	}
}

func (st *monitorState) tick(cfg Config) {
	now := time.Now()

	// 计算本轮真实流逝秒数：若跨度 > 15s（说明电脑刚从休眠/睡眠唤醒），不把休眠时间虚增进任何游戏或软件时长
	var deltaSec int64
	if st.lastTickAt.IsZero() {
		deltaSec = int64(cfg.IntervalSec)
		if deltaSec < 1 {
			deltaSec = 1
		}
	} else {
		elapsed := now.Sub(st.lastTickAt)
		if elapsed > 15*time.Second || elapsed <= 0 {
			deltaSec = 1
		} else {
			deltaSec = int64(elapsed.Seconds() + 0.5)
			if deltaSec < 1 {
				deltaSec = 1
			}
			if deltaSec > 15 {
				deltaSec = 15
			}
		}
	}
	st.lastTickAt = now

	procs, err := listProcesses()
	var game *Game
	var proc *ProcInfo
	var runningInsts []runningGameInst
	if err == nil {
		game, proc = pickLatest(cfg.Games, procs)
		runningInsts = findRunningMonitoredGameInstances(cfg.Games, procs)
	}

	if game != nil && proc != nil {
		switch {
		case st.active == nil || st.active.GameID != game.ID:
			st.finishActive()
			st.startActive(game, proc)
		case st.active.PID != proc.PID:
			// 若是同一款游戏在一次启动中从「启动器壳进程」无缝切换到「真实游戏主程序」（间隔 <= 120s），
			// 直接在同一会话上平滑过户 PID，不切碎会话时长！
			if now.Sub(st.active.Start) <= 120*time.Second && isLikelyLauncherExe(st.active.Process, 0) && !isLikelyLauncherExe(proc.Name, 0) {
				log.Printf("[session] 启动器已移交真实游戏主进程 %s -> %s (pid %d -> %d)，无缝续接会话",
					st.active.Process, proc.Name, st.active.PID, proc.PID)
				st.active.PID = proc.PID
				st.active.Process = proc.Name
			} else if proc.PID != 1 { // PID=1 为 Steam RunningAppID 虚拟占位，若已有真实会话不反复重置
				st.finishActive()
				st.startActive(game, proc)
			}
		}
		if st.active != nil {
			st.active.ActiveSec += deltaSec
			if st.lastActiveSave.IsZero() || now.Sub(st.lastActiveSave) >= 15*time.Second {
				st.lastActiveSave = now
				writeActive(&activeSnapshot{
					GameID:    st.active.GameID,
					Process:   st.active.Process,
					Display:   game.Display,
					Start:     st.active.Start.Unix(),
					ActiveSec: st.active.ActiveSec,
				})
			}
		}
	} else {
		st.finishActive()
	}

	var payload udpPayload
	if st.active != nil && game != nil {
		up := sessionUp(st.active, now)
		payload = udpPayload{
			Running: true,
			Name:    game.Display,
			Up:      up,
			Today:   TodayTotalExcluding(st.active.GameID, st.active.Process, st.active.Start.Unix()) + up,
		}
	} else {
		payload = udpPayload{
			Running: false,
			Name:    "",
			Up:      0,
			Today:   TodayTotalSeconds(),
		}
	}

	sendErr := st.sender.Send(cfg.Target(), payload)

	// 累计每日记录：监控游戏完全对齐 Steam 按进程运行计，普通软件按前台窗口计，总时长墙钟去重
	var curWatching *NowWatching
	if st.blog != nil {
		curWatching = st.blog.CurrentWatching()
	}
	recordDailyUsageTick(cfg, deltaSec, runningInsts, curWatching)

	var curIcon, curBlogName string
	if payload.Running && game != nil {
		curIcon = iconDataURL(game.Exe)
		if curIcon == "" && proc != nil && proc.Path != "" {
			curIcon = iconDataURL(proc.Path)
		}
		if len(curIcon) > 128000 {
			curIcon = ""
		}
		curBlogName = game.BlogName
	}

	// 非阻塞投递博客状态快照
	if st.blog != nil {
		bs := blogSnapshot{
			Enabled:              cfg.BlogSyncEnabled,
			URL:                  cfg.BlogURL,
			Token:                cfg.BlogToken,
			IntervalSec:          cfg.BlogIntervalSec,
			SyncMusic:            cfg.SyncMusic,
			IgnoreBrowserMusic:   cfg.IgnoreBrowserMusic,
			SyncVideo:            cfg.SyncVideo,
			VideoOnlyKnownSites:  cfg.VideoOnlyKnownSites,
			HideVideoTitleOnBlog: cfg.HideVideoTitleOnBlog,
			Running:              payload.Running,
			GameSyncBlog:         true,
			UpSeconds:            payload.Up,
			TodaySeconds:         payload.Today,
		}
		if payload.Running && game != nil {
			bs.GameSyncBlog = game.ShouldSyncBlog()
			bs.GameID = game.ID
			bs.AppID = game.AppID
			bs.IconBase64 = curIcon
			if game.BlogName != "" {
				bs.Display = game.BlogName
			} else {
				bs.Display = game.Display
			}
			if proc != nil && proc.Name != "" {
				bs.Process = proc.Name
			} else {
				bs.Process = game.Process
			}
		}
		st.blog.Update(bs)
	}

	// 读取今日屏幕时长快照给概览页
	todayKeyStr := todayKey(now)
	var screenSec, mediaSec int64
	usageMu.Lock()
	if d := usageStore.Days[todayKeyStr]; d != nil {
		screenSec = d.TotalSeconds
		mediaSec = d.MediaSeconds
	}
	usageMu.Unlock()

	setLive(func(l *LiveStatus) {
		l.Running = payload.Running
		l.Today = payload.Today
		l.Target = cfg.Target()
		l.Autostart = cfg.Autostart
		l.DailyScreenSeconds = screenSec
		l.DailyMediaSeconds = mediaSec
		if payload.Running {
			l.Name = payload.Name
			l.BlogName = curBlogName
			l.GameIcon = curIcon
			l.Up = payload.Up
			l.ExeName = ""
			if proc != nil {
				l.ExeName = proc.Name
			}
		} else {
			l.Name = ""
			l.BlogName = ""
			l.GameIcon = ""
			l.Up = 0
			l.ExeName = ""
		}
		if sendErr != nil {
			l.ESP32OK = false
			l.ESP32Err = sendErr.Error()
		} else {
			l.ESP32OK = true
			l.ESP32Err = ""
			l.LastSent = now.Unix()
		}
	})
}

func (st *monitorState) startActive(g *Game, p *ProcInfo) {
	var resumedSec int64
	if snap := loadActiveSnapshot(); snap != nil && snap.GameID == g.ID && snap.Start == p.Created.Unix() && snap.ActiveSec > 0 {
		resumedSec = snap.ActiveSec
	}
	st.active = &activeSession{
		GameID:    g.ID,
		Process:   p.Name,
		PID:       p.PID,
		Start:     p.Created,
		ActiveSec: resumedSec,
	}
	st.lastActiveSave = time.Now()
	writeActive(&activeSnapshot{
		GameID:    g.ID,
		Process:   p.Name,
		Display:   g.Display,
		Start:     p.Created.Unix(),
		ActiveSec: resumedSec,
	})
	if resumedSec > 0 {
		log.Printf("[session] 续接 %s (%s pid=%d) 已累计 %s", g.Display, p.Name, p.PID, fmtDuration(resumedSec))
	} else {
		log.Printf("[session] 开始 %s (%s pid=%d) 起于 %s", g.Display, p.Name, p.PID, p.Created.Format("15:04:05"))
	}
}

func (st *monitorState) finishActive() {
	if st.active == nil {
		return
	}
	end := time.Now()
	dur := sessionUp(st.active, end)
	rec := SessionRecord{
		GameID:  st.active.GameID,
		Process: st.active.Process,
		Display: displayOf(st.active.GameID),
		Start:   st.active.Start.Unix(),
		End:     end.Unix(),
		Dur:     dur,
		Day:     todayKey(st.active.Start),
	}
	st.active = nil
	writeActive(nil)

	if dur <= 0 {
		return
	}
	appendSession(rec)
	log.Printf("[session] 结束 %s 时长 %s", rec.Display, fmtDuration(dur))
}

func displayOf(gameID string) string {
	cfg, err := LoadConfig()
	if err != nil {
		return ""
	}
	for _, g := range cfg.Games {
		if g.ID == gameID {
			return g.Display
		}
	}
	return ""
}

func fmtDuration(sec int64) string {
	if sec < 0 {
		sec = 0
	}
	h := sec / 3600
	m := (sec % 3600) / 60
	s := sec % 60
	if h > 0 {
		return itoa(h) + "h" + pad2(m) + "m" + pad2(s) + "s"
	}
	if m > 0 {
		return itoa(m) + "m" + pad2(s) + "s"
	}
	return itoa(s) + "s"
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		b[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

func pad2(v int64) string {
	if v < 10 {
		return "0" + itoa(v)
	}
	return itoa(v)
}
