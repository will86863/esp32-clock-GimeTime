package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestConfigBackwardCompat(t *testing.T) {
	dir := t.TempDir()
	cfgMu.Lock()
	oldPath := cfgPath
	cfgPath = filepath.Join(dir, "config.json")
	cfgMu.Unlock()
	t.Cleanup(func() {
		cfgMu.Lock()
		cfgPath = oldPath
		cfgMu.Unlock()
	})

	legacy := `{
  "esp32_ip": "192.168.5.86",
  "esp32_port": 5005,
  "interval_sec": 1,
  "autostart": true,
  "start_hidden": true,
  "games": [
    {
      "id": "g1",
      "exe": "D:\\GAME\\Ever17\\EVER17PC.exe",
      "process": "EVER17PC.exe",
      "display": "EVER17",
      "appid": "",
      "source": "lnk"
    }
  ]
}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(legacy), 0o644); err != nil {
		t.Fatalf("写旧配置失败: %v", err)
	}

	cfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("加载旧配置失败: %v", err)
	}
	if cfg.BlogSyncEnabled {
		t.Fatalf("旧配置默认不应开启博客同步")
	}
	if cfg.BlogURL != defaultBlogURL {
		t.Fatalf("默认 BlogURL 应为 %q，得到 %q", defaultBlogURL, cfg.BlogURL)
	}
	if cfg.BlogIntervalSec != 15 {
		t.Fatalf("默认 BlogIntervalSec 应为 15，得到 %d", cfg.BlogIntervalSec)
	}
	if !cfg.SyncMusic || !cfg.IgnoreBrowserMusic {
		t.Fatalf("默认应开启音乐同步并忽略浏览器媒体")
	}
	if len(cfg.Games) != 1 || cfg.Games[0].Display != "EVER17" {
		t.Fatalf("旧游戏列表丢失: %+v", cfg.Games)
	}
}

func TestPostBlogHeartbeatAndAuth(t *testing.T) {
	var gotToken string
	var gotPayload blogHeartbeatPayload

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/presence/heartbeat" {
			http.NotFound(w, r)
			return
		}
		gotToken = r.Header.Get("X-Presence-Token")
		if gotToken != "secret-token-123" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if err := json.NewDecoder(r.Body).Decode(&gotPayload); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer srv.Close()

	client := &http.Client{Timeout: 3 * time.Second}
	endpoint := normalizeBlogHeartbeatURL(srv.URL)

	// 1. 错误 Token 必须报校验失败
	if err := postBlogHeartbeat(client, endpoint, "wrong", blogHeartbeatPayload{}); err == nil {
		t.Fatalf("错误 Token 应返回错误")
	}

	// 2. 正确 Token 完整送达游戏与正在听音乐
	want := blogHeartbeatPayload{
		Running:      true,
		GameID:       "fe87bac07255cc3b",
		Display:      "Ever17 时光的羁绊",
		Process:      "EVER17PC.exe",
		UpSeconds:    1234,
		TodaySeconds: 5678,
		NowPlaying: &NowPlaying{
			Title:  "Karma",
			Artist: "阿保剛",
			App:    "网易云音乐",
		},
	}
	if err := postBlogHeartbeat(client, endpoint, "secret-token-123", want); err != nil {
		t.Fatalf("正常心跳上报失败: %v", err)
	}
	if !gotPayload.Running || gotPayload.Display != want.Display || gotPayload.UpSeconds != 1234 {
		t.Fatalf("服务端收到的游戏字段不符: %+v", gotPayload)
	}
	if gotPayload.NowPlaying == nil || gotPayload.NowPlaying.Title != "Karma" || gotPayload.NowPlaying.App != "网易云音乐" {
		t.Fatalf("服务端收到的音乐字段不符: %+v", gotPayload.NowPlaying)
	}
}

func TestSMTCReadAndHelpers(t *testing.T) {
	if !isBrowserMediaApp("Chrome.exe") || !isBrowserMediaApp("MSEdge") {
		t.Fatalf("浏览器媒体识别失败")
	}
	if isBrowserMediaApp("cloudmusic.exe") {
		t.Fatalf("网易云音乐不应被识别为浏览器")
	}
	if got := friendlyMediaAppName("cloudmusic.exe"); got != "网易云音乐" {
		t.Fatalf("友好名称错误: %q", got)
	}

	// 实机调用 WinRT SMTC，确认不会崩溃或返回致命错误
	np, err := readNowPlayingSMTC(true)
	if err != nil {
		t.Logf("SMTC 读取返回（可能无活跃媒体会话）: %v", err)
	} else if np != nil {
		t.Logf("实机读到正在播放: %s - %s (%s)", np.Title, np.Artist, np.App)
	} else {
		t.Logf("实机当前无正在播放的非浏览器音乐")
	}
}

func TestConfigSaveConcurrencyAndPersistence(t *testing.T) {
	dir := t.TempDir()
	cfgMu.Lock()
	oldPath := cfgPath
	cfgPath = filepath.Join(dir, "config.json")
	cfgMu.Unlock()
	t.Cleanup(func() {
		cfgMu.Lock()
		cfgPath = oldPath
		cfgMu.Unlock()
	})

	initCfg := defaultConfig()
	initCfg.BlogURL = "https://blog.example.com"
	initCfg.Games = []Game{{
		ID:      "g-keep",
		Exe:     `D:\GAME\Ever17\EVER17PC.exe`,
		Process: "EVER17PC.exe",
		Display: "EVER17",
		Source:  "lnk",
	}}
	if err := SaveConfig(initCfg); err != nil {
		t.Fatalf("初始化保存失败: %v", err)
	}

	loaded, err := LoadConfig()
	if err != nil {
		t.Fatalf("加载配置失败: %v", err)
	}
	if loaded.BlogURL != "https://blog.example.com" {
		t.Fatalf("BlogURL 读取不符: got %q, want %q", loaded.BlogURL, "https://blog.example.com")
	}

	// 模拟监控线程高频 LoadConfig 与设置页高频保存并发
	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				_, _ = LoadConfig()
			}
		}
	}()

	app := NewApp("test")
	for i := 0; i < 40; i++ {
		next := defaultConfig()
		next.Games = nil // 模拟前端传入旧/空 Games，确认磁盘 Games 不被覆盖
		next.BlogSyncEnabled = true
		next.BlogURL = "https://blog.example.com"
		next.BlogToken = "tok-persist-check"
		next.BlogIntervalSec = 20
		next.SyncMusic = true
		next.IgnoreBrowserMusic = false
		if _, err := app.SaveConfig(next); err != nil {
			close(stop)
			wg.Wait()
			t.Fatalf("第 %d 次并发 SaveConfig 失败: %v", i, err)
		}
	}
	close(stop)
	wg.Wait()

	finalCfg, err := LoadConfig()
	if err != nil {
		t.Fatalf("最终读取失败: %v", err)
	}
	if !finalCfg.BlogSyncEnabled || finalCfg.BlogURL != "https://blog.example.com" || finalCfg.BlogToken != "tok-persist-check" || finalCfg.BlogIntervalSec != 20 || finalCfg.IgnoreBrowserMusic {
		t.Fatalf("博客配置未正确持久化: %+v", finalCfg)
	}
	if len(finalCfg.Games) != 1 || finalCfg.Games[0].ID != "g-keep" {
		t.Fatalf("磁盘 Games 列表被意外修改: %+v", finalCfg.Games)
	}
}

func TestParseSteamFamilyGroupFromVDF(t *testing.T) {
	sample := `"UserLocalConfigStore"
{
	"FamilyGroup"
	{
		"groupid"		"10000001"
		"name"		"Demo Family"
		"country"		""
		"role"		"1"
		"version"		"1"
		"members"
		{
			"0"
			{
				"accountid"		"39734273"
				"role"		"1"
			}
			"1"
			{
				"accountid"		"39734274"
				"role"		"1"
			}
		}
	}
}`
	info := parseSteamFamilyGroupFromVDF(sample)
	if info == nil {
		t.Fatalf("未能解析 FamilyGroup")
	}
	if info.GroupID != "10000001" || info.GroupName != "Demo Family" {
		t.Fatalf("组信息解析不符: %+v", info)
	}
	if len(info.MemberSteamIDs) != 2 || info.MemberSteamIDs[0] != "76561198000000001" || info.MemberSteamIDs[1] != "76561198000000002" {
		t.Fatalf("成员 SteamID64 转换不符: %+v", info.MemberSteamIDs)
	}
}
