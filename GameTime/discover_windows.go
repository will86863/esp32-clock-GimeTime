//go:build windows

package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// ============================================================
// 程序人性化发现与图标/友好名称提取：
//   1. 目前正在运行的窗口程序（EnumWindows + 图标 + 窗口标题/文件描述）
//   2. 本机所有 Steam 库已安装游戏（appmanifest_*.acf + 主 exe 智能推断）
//   3. 电脑已安装的桌面程序（开始菜单快捷方式扫描 + 图标 + 友好名）
// ============================================================

var (
	versionDLL                 = syscall.NewLazyDLL("version.dll")
	procGetFileVersionInfoSize = versionDLL.NewProc("GetFileVersionInfoSizeW")
	procGetFileVersionInfo     = versionDLL.NewProc("GetFileVersionInfoW")
	procVerQueryValue          = versionDLL.NewProc("VerQueryValueW")

	procEnumWindows          = user32.NewProc("EnumWindows")
	procEnumChildWindows     = user32.NewProc("EnumChildWindows")
	procIsWindowVisible      = user32.NewProc("IsWindowVisible")
	procGetWindowTextW       = user32.NewProc("GetWindowTextW")
	procGetWindowTextLengthW = user32.NewProc("GetWindowTextLengthW")
	procGetWindowThreadPID   = user32.NewProc("GetWindowThreadProcessId")
	procGetForegroundWindow  = user32.NewProc("GetForegroundWindow")
	procGetLastInputInfo     = user32.NewProc("GetLastInputInfo")
)

// DiscoveredApp 供前端「从运行中 / Steam库 / 已安装软件选择」面板展示。
type DiscoveredApp struct {
	Exe              string `json:"exe"`
	Process          string `json:"process"`
	Title            string `json:"title"`
	SuggestedDisplay string `json:"suggested_display"`
	AppID            string `json:"appid,omitempty"`
	Source           string `json:"source"` // "running" | "steam" | "installed"
	Icon             string `json:"icon"`
	AlreadyAdded     bool   `json:"already_added"`
	Running          bool   `json:"running"`
}

var (
	friendlyNameMu    sync.Mutex
	friendlyNameCache = map[string]string{}
)

// 内置常见程序友好中文/标准显示名映射（当 FileDescription 为空或英文缩写时更人性化）
var builtinFriendlyAppNames = map[string]string{
	"chrome.exe":          "Google Chrome",
	"msedge.exe":          "Microsoft Edge",
	"firefox.exe":         "Firefox 浏览器",
	"brave.exe":           "Brave 浏览器",
	"arc.exe":             "Arc 浏览器",
	"wechat.exe":          "微信",
	"weixin.exe":          "微信",
	"wechatappex.exe":     "微信内置页面",
	"qq.exe":              "QQ",
	"tim.exe":             "TIM",
	"telegram.exe":        "Telegram",
	"discord.exe":         "Discord",
	"kook.exe":            "KOOK",
	"cloudmusic.exe":      "网易云音乐",
	"qqmusic.exe":         "QQ 音乐",
	"spotify.exe":         "Spotify",
	"foobar2000.exe":      "Foobar2000",
	"potplayer.exe":       "PotPlayer",
	"potplayermini64.exe": "PotPlayer",
	"potplayermini.exe":   "PotPlayer",
	"vlc.exe":             "VLC 播放器",
	"mpv.exe":             "mpv 播放器",
	"bilibili.exe":        "哔哩哔哩",
	"code.exe":            "VS Code",
	"cursor.exe":          "Cursor",
	"antigravity.exe":     "Antigravity",
	"idea64.exe":          "IntelliJ IDEA",
	"goland64.exe":        "GoLand",
	"pycharm64.exe":       "PyCharm",
	"webstorm64.exe":      "WebStorm",
	"windowsterminal.exe": "Windows 终端",
	"powershell.exe":      "PowerShell",
	"pwsh.exe":            "PowerShell 7",
	"cmd.exe":             "命令提示符",
	"steam.exe":           "Steam 客户端",
	"epicgameslauncher.exe": "Epic Games",
	"flclash.exe":         "FlClash",
	"clashverge.exe":      "Clash Verge",
	"obsidian.exe":        "Obsidian",
	"notion.exe":          "Notion",
	"winword.exe":         "Microsoft Word",
	"excel.exe":           "Microsoft Excel",
	"powerpnt.exe":        "Microsoft PowerPoint",
	"wps.exe":             "WPS Office",
	"photoshop.exe":       "Adobe Photoshop",
	"premiere.exe":        "Adobe Premiere",
	"blender.exe":         "Blender",
}

// 系统外壳与后台噪音进程（不出现在推荐列表，默认也不上传到博客）
var systemNoiseProcesses = map[string]bool{
	"explorer.exe":                true,
	"searchhost.exe":              true,
	"searchapp.exe":               true,
	"shellexperiencehost.exe":     true,
	"startmenuexperiencehost.exe": true,
	"applicationframehost.exe":    true,
	"textinputhost.exe":           true,
	"systemsettings.exe":          true,
	"lockapp.exe":                 true,
	"logonui.exe":                 true,
	"dwm.exe":                     true,
	"csrss.exe":                   true,
	"svchost.exe":                 true,
	"sihost.exe":                  true,
	"taskhostw.exe":               true,
	"ctfmon.exe":                  true,
	"conhost.exe":                 true,
	"dllhost.exe":                 true,
	"rundll32.exe":                true,
	"smartscreen.exe":             true,
	"consent.exe":                 true,
	"widgets.exe":                 true,
	"widgetservice.exe":           true,
	"securityhealthsystray.exe":   true,
	"gametime.exe":                true,
}

func isSystemNoiseProcess(procName string) bool {
	return systemNoiseProcesses[strings.ToLower(strings.TrimSpace(procName))]
}

// friendlyNameForExe 获取 exe 的友好可读名称（优先用户别名 -> 已添加游戏名 -> 内置字典 -> PE FileDescription -> 文件名）。
func friendlyNameForExe(exePath, procName string, cfg *Config) string {
	base := strings.TrimSpace(procName)
	if base == "" && exePath != "" {
		base = filepath.Base(exePath)
	}
	lowBase := strings.ToLower(base)

	if cfg != nil {
		if alias, ok := cfg.AppAliases[lowBase]; ok && strings.TrimSpace(alias) != "" {
			return strings.TrimSpace(alias)
		}
		normExe := normPath(exePath)
		for _, g := range cfg.Games {
			if (normExe != "" && normPath(g.Exe) == normExe) || strings.EqualFold(g.Process, base) {
				if g.BlogName != "" {
					return g.BlogName
				}
				if g.Display != "" {
					return g.Display
				}
			}
		}
	}

	if v, ok := builtinFriendlyAppNames[lowBase]; ok {
		return v
	}

	key := normPath(exePath)
	if key != "" {
		friendlyNameMu.Lock()
		if cached, ok := friendlyNameCache[key]; ok {
			friendlyNameMu.Unlock()
			if cached != "" {
				return cached
			}
			return strings.TrimSuffix(base, filepath.Ext(base))
		}
		friendlyNameMu.Unlock()

		desc := strings.TrimSpace(readPEFileDescription(exePath))
		friendlyNameMu.Lock()
		friendlyNameCache[key] = desc
		friendlyNameMu.Unlock()
		if desc != "" {
			return desc
		}
	}

	if base == "" {
		return "未知程序"
	}
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// readPEFileDescription 通过 version.dll 读取 exe 版本资源中的 FileDescription 或 ProductName。
func readPEFileDescription(exePath string) string {
	if exePath == "" {
		return ""
	}
	p, err := syscall.UTF16PtrFromString(exePath)
	if err != nil {
		return ""
	}
	var dummy uint32
	sz, _, _ := procGetFileVersionInfoSize.Call(uintptr(unsafe.Pointer(p)), uintptr(unsafe.Pointer(&dummy)))
	if sz == 0 || sz > 2*1024*1024 {
		return ""
	}
	buf := make([]byte, sz)
	ok, _, _ := procGetFileVersionInfo.Call(
		uintptr(unsafe.Pointer(p)),
		0,
		sz,
		uintptr(unsafe.Pointer(&buf[0])),
	)
	if ok == 0 {
		return ""
	}

	// 读取 VarFileInfo\Translation 获取真实语言代码页
	subTrans, _ := syscall.UTF16PtrFromString(`\VarFileInfo\Translation`)
	var transPtr uintptr
	var transLen uint32
	var prefixes []string
	if r, _, _ := procVerQueryValue.Call(
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(subTrans)),
		uintptr(unsafe.Pointer(&transPtr)),
		uintptr(unsafe.Pointer(&transLen)),
	); r != 0 && transPtr != 0 && transLen >= 4 {
		lang := *(*uint16)(unsafe.Pointer(transPtr))
		cp := *(*uint16)(unsafe.Pointer(transPtr + 2))
		prefixes = append(prefixes, hex4(lang)+hex4(cp))
	}
	// 常见语言代码页兜底（简体中文、英文美国、Unicode 中性）
	prefixes = append(prefixes, "080404b0", "040904b0", "040904e4", "000004b0")

	for _, lc := range prefixes {
		for _, field := range []string{"FileDescription", "ProductName"} {
			q, err := syscall.UTF16PtrFromString(`\StringFileInfo\` + lc + `\` + field)
			if err != nil {
				continue
			}
			var valPtr uintptr
			var valLen uint32
			r, _, _ := procVerQueryValue.Call(
				uintptr(unsafe.Pointer(&buf[0])),
				uintptr(unsafe.Pointer(q)),
				uintptr(unsafe.Pointer(&valPtr)),
				uintptr(unsafe.Pointer(&valLen)),
			)
			if r != 0 && valPtr != 0 && valLen > 0 && valLen < 256 {
				u16 := unsafe.Slice((*uint16)(unsafe.Pointer(valPtr)), valLen)
				s := strings.TrimSpace(windows.UTF16ToString(u16))
				if s != "" && !strings.EqualFold(s, "Application") && !strings.HasSuffix(strings.ToLower(s), " setup") {
					return s
				}
			}
		}
	}
	return ""
}

func hex4(v uint16) string {
	const digits = "0123456789abcdef"
	return string([]byte{
		digits[(v>>12)&0xf],
		digits[(v>>8)&0xf],
		digits[(v>>4)&0xf],
		digits[v&0xf],
	})
}

type winEntry struct {
	hwnd  uintptr
	pid   uint32
	title string
}

// listVisibleWindows 枚举当前桌面上所有可见且有标题的顶层窗口。
func listVisibleWindows() []winEntry {
	var list []winEntry
	cb := syscall.NewCallback(func(hwnd uintptr, lparam uintptr) uintptr {
		vis, _, _ := procIsWindowVisible.Call(hwnd)
		if vis == 0 {
			return 1
		}
		tlen, _, _ := procGetWindowTextLengthW.Call(hwnd)
		if tlen == 0 || tlen > 512 {
			return 1
		}
		buf := make([]uint16, tlen+1)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), tlen+1)
		if n == 0 {
			return 1
		}
		title := strings.TrimSpace(windows.UTF16ToString(buf[:n]))
		if title == "" || title == "Program Manager" || title == "Windows Input Experience" || title == "Microsoft Text Input Application" {
			return 1
		}
		var pid uint32
		_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
		if pid == 0 {
			return 1
		}
		list = append(list, winEntry{hwnd: hwnd, pid: pid, title: title})
		return 1
	})
	_, _, _ = procEnumWindows.Call(cb, 0)
	return list
}

func queryExeByPID(pid uint32) string {
	if pid == 0 {
		return ""
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return ""
	}
	defer windows.CloseHandle(h)
	return queryProcessPath(h)
}

func suggestOLEDName(title, procName string) string {
	raw := strings.TrimSuffix(procName, filepath.Ext(procName))
	// 若标题本身主要是 ASCII 字母数字（如英文游戏名），优先压缩标题
	asciiCount := 0
	runeCount := 0
	for _, r := range title {
		runeCount++
		if r >= 32 && r <= 126 {
			asciiCount++
		}
	}
	if runeCount > 0 && asciiCount*10 >= runeCount*8 {
		s := sanitizeDisplay(title)
		if s != "" && s != "GAME" {
			return s
		}
	}
	return sanitizeDisplay(raw)
}

// ListRunningApps 列出当前正在运行且有桌面窗口的应用程序（带图标、友好名与窗口标题）。
func ListRunningApps(cfg Config) []DiscoveredApp {
	addedMap := map[string]bool{}
	for _, g := range cfg.Games {
		if p := normPath(g.Exe); p != "" {
			addedMap[p] = true
		}
	}

	wins := listVisibleWindows()
	seenExe := map[string]bool{}
	var out []DiscoveredApp

	for _, w := range wins {
		exe := queryExeByPID(w.pid)
		if exe == "" {
			continue
		}
		np := normPath(exe)
		if np == "" || seenExe[np] {
			continue
		}
		proc := filepath.Base(exe)
		if isSystemNoiseProcess(proc) {
			continue
		}
		seenExe[np] = true

		friendly := friendlyNameForExe(exe, proc, &cfg)
		title := friendly
		if w.title != "" && !strings.EqualFold(w.title, friendly) && len([]rune(w.title)) <= 42 {
			// 若友名只是文件名而窗口标题更有辨识度（如视觉小说中文窗口标题），采用友好组合
			if friendly == strings.TrimSuffix(proc, filepath.Ext(proc)) {
				title = w.title
			}
		}

		out = append(out, DiscoveredApp{
			Exe:              exe,
			Process:          proc,
			Title:            title,
			SuggestedDisplay: suggestOLEDName(title, proc),
			Source:           "running",
			Icon:             iconDataURL(exe),
			AlreadyAdded:     addedMap[np],
			Running:          true,
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].AlreadyAdded != out[j].AlreadyAdded {
			return !out[i].AlreadyAdded
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out
}

var skipSteamAppIDs = map[string]bool{
	"228980": true, // Steamworks Common Redistributables
	"250820": true, // SteamVR
}

var reManifestAppID = regexp.MustCompile(`^appmanifest_(\d+)\.acf$`)

// ListInstalledSteamGames 扫描本机所有 Steam 库文件夹，列出全部已安装的 Steam 游戏及推荐主程序 exe。
func ListInstalledSteamGames(cfg Config) []DiscoveredApp {
	addedExe := map[string]bool{}
	addedAppID := map[string]bool{}
	for _, g := range cfg.Games {
		if p := normPath(g.Exe); p != "" {
			addedExe[p] = true
		}
		if g.AppID != "" {
			addedAppID[g.AppID] = true
		}
	}

	runningProcs := map[string]bool{}
	if procs, err := listProcesses(); err == nil {
		for _, p := range procs {
			if p.Path != "" {
				runningProcs[normPath(p.Path)] = true
			}
		}
	}

	seenAppID := map[string]bool{}
	var out []DiscoveredApp

	for _, lib := range steamLibraries() {
		steamapps := filepath.Join(lib, "steamapps")
		entries, err := os.ReadDir(steamapps)
		if err != nil {
			continue
		}
		for _, ent := range entries {
			if ent.IsDir() {
				continue
			}
			m := reManifestAppID.FindStringSubmatch(ent.Name())
			if len(m) < 2 {
				continue
			}
			appid := m[1]
			if skipSteamAppIDs[appid] || seenAppID[appid] {
				continue
			}
			seenAppID[appid] = true

			sg, ok := findAppManifest(appid)
			if !ok || sg == nil || !sg.Installed || sg.FullPath == "" {
				continue
			}
			lowName := strings.ToLower(sg.Name)
			if strings.Contains(lowName, "proton ") || strings.Contains(lowName, "steam linux runtime") || strings.Contains(lowName, "redistributable") {
				continue
			}

			cands := ListExeCandidates(sg, 6)
			if len(cands) == 0 {
				continue
			}
			best := cands[0]
			np := normPath(best.Path)
			already := addedAppID[appid] || (np != "" && addedExe[np])

			title := strings.TrimSpace(sg.Name)
			if title == "" {
				title = strings.TrimSuffix(best.Name, filepath.Ext(best.Name))
			}
			icon := best.Icon
			if icon == "" {
				icon = iconDataURL(best.Path)
			}

			out = append(out, DiscoveredApp{
				Exe:              best.Path,
				Process:          best.Name,
				Title:            title,
				SuggestedDisplay: suggestOLEDName(title, best.Name),
				AppID:            appid,
				Source:           "steam",
				Icon:             icon,
				AlreadyAdded:     already,
				Running:          runningProcs[np],
			})
		}
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].AlreadyAdded != out[j].AlreadyAdded {
			return !out[i].AlreadyAdded
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	return out
}

// AutoSyncLocalSteamGames 当开启「自动添加本机 Steam 游戏」时，静默把未入库的本地 Steam 游戏加入监控列表。
func AutoSyncLocalSteamGames() int {
	cfg, err := LoadConfig()
	if err != nil || !cfg.AutoAddSteam {
		return 0
	}
	found := ListInstalledSteamGames(cfg)
	added := 0
	for _, item := range found {
		if item.AlreadyAdded || item.Exe == "" {
			continue
		}
		disp, err := ValidateDisplay(item.SuggestedDisplay)
		if err != nil {
			disp = sanitizeDisplay(item.SuggestedDisplay)
		}
		cfg.Games = append(cfg.Games, Game{
			ID:       newID(),
			Exe:      item.Exe,
			Process:  item.Process,
			Display:  disp,
			BlogName: item.Title,
			AppID:    item.AppID,
			Source:   "steam",
		})
		added++
	}
	if added > 0 {
		_ = SaveConfig(cfg)
	}
	return added
}

var skipShortcutKeywords = []string{
	"uninstall", "uninst", "卸载", "更新", "update", "manual", "help",
	"帮助", "说明", "readme", "website", "官网", "command prompt", "developer command",
	"powershell", "diagnostic", "repair", "修复", "配置工具",
}

// ListInstalledDesktopApps 扫描系统与用户「开始菜单」及「桌面」快捷方式，列出已安装的桌面软件。
func ListInstalledDesktopApps(cfg Config) []DiscoveredApp {
	addedMap := map[string]bool{}
	for _, g := range cfg.Games {
		if p := normPath(g.Exe); p != "" {
			addedMap[p] = true
		}
	}

	var roots []string
	if pd := os.Getenv("ProgramData"); pd != "" {
		roots = append(roots, filepath.Join(pd, `Microsoft\Windows\Start Menu\Programs`))
	}
	if ad := os.Getenv("APPDATA"); ad != "" {
		roots = append(roots, filepath.Join(ad, `Microsoft\Windows\Start Menu\Programs`))
	}
	if up := os.Getenv("USERPROFILE"); up != "" {
		roots = append(roots, filepath.Join(up, "Desktop"))
	}

	seenExe := map[string]bool{}
	var out []DiscoveredApp

	for _, root := range roots {
		_ = filepath.Walk(root, func(p string, info os.FileInfo, err error) error {
			if err != nil || info == nil || info.IsDir() {
				return nil
			}
			if !strings.EqualFold(filepath.Ext(p), ".lnk") {
				return nil
			}
			shortcutName := strings.TrimSpace(strings.TrimSuffix(info.Name(), filepath.Ext(info.Name())))
			lowName := strings.ToLower(shortcutName)
			for _, kw := range skipShortcutKeywords {
				if strings.Contains(lowName, kw) {
					return nil
				}
			}

			target, err := resolveLnk(p)
			if err != nil || target == "" || !strings.EqualFold(filepath.Ext(target), ".exe") {
				return nil
			}
			st, err := os.Stat(target)
			if err != nil || st.IsDir() {
				return nil
			}

			np := normPath(target)
			if np == "" || seenExe[np] {
				return nil
			}
			proc := filepath.Base(target)
			if isSystemNoiseProcess(proc) {
				return nil
			}
			lowProc := strings.ToLower(proc)
			for _, b := range exeBlocklist {
				if strings.Contains(lowProc, b) {
					return nil
				}
			}
			seenExe[np] = true

			title := shortcutName
			if title == "" {
				title = friendlyNameForExe(target, proc, &cfg)
			}

			out = append(out, DiscoveredApp{
				Exe:              target,
				Process:          proc,
				Title:            title,
				SuggestedDisplay: suggestOLEDName(title, proc),
				Source:           "installed",
				Icon:             iconDataURL(target),
				AlreadyAdded:     addedMap[np],
				Running:          false,
			})
			return nil
		})
	}

	sort.SliceStable(out, func(i, j int) bool {
		if out[i].AlreadyAdded != out[j].AlreadyAdded {
			return !out[i].AlreadyAdded
		}
		return strings.ToLower(out[i].Title) < strings.ToLower(out[j].Title)
	})
	if len(out) > 600 {
		out = out[:600]
	}
	paths := make([]string, 0, len(out))
	for _, it := range out {
		if it.Icon == "" && it.Exe != "" {
			paths = append(paths, it.Exe)
		}
	}
	warmIconDataURLs(paths)
	for i := range out {
		if out[i].Icon == "" && out[i].Exe != "" {
			out[i].Icon = iconDataURL(out[i].Exe)
		}
	}
	return out
}

type lastInputInfo struct {
	CbSize uint32
	DwTime uint32
}

var (
	kernel32DLL      = syscall.NewLazyDLL("kernel32.dll")
	procGetTickCount = kernel32DLL.NewProc("GetTickCount")
)

// userIdleSeconds 返回距离用户最近一次键盘/鼠标输入的秒数。
func userIdleSeconds() int {
	var lii lastInputInfo
	lii.CbSize = uint32(unsafe.Sizeof(lii))
	r, _, _ := procGetLastInputInfo.Call(uintptr(unsafe.Pointer(&lii)))
	if r == 0 {
		return 0
	}
	tick, _, _ := procGetTickCount.Call()
	nowTick := uint32(tick)
	if nowTick < lii.DwTime {
		return 0
	}
	return int((nowTick - lii.DwTime) / 1000)
}

// resolveUWPChildPID 针对 Win11 UWP 应用（壳进程为 ApplicationFrameHost.exe），枚举子窗口找出真实业务进程 PID。
func resolveUWPChildPID(parentHwnd uintptr, hostPID uint32) uint32 {
	var foundPID uint32
	cb := syscall.NewCallback(func(childHwnd uintptr, _ uintptr) uintptr {
		var cpid uint32
		_, _, _ = procGetWindowThreadPID.Call(childHwnd, uintptr(unsafe.Pointer(&cpid)))
		if cpid != 0 && cpid != hostPID {
			foundPID = cpid
			return 0
		}
		return 1
	})
	_, _, _ = procEnumChildWindows.Call(parentHwnd, cb, 0)
	return foundPID
}

// foregroundAppPath 返回当前前台激活窗口所属的 exe 完整路径与窗口标题（自动穿透 UWP ApplicationFrameHost）。
func foregroundAppPath() (exePath string, procName string, winTitle string) {
	exePath, procName, winTitle, _ = foregroundAppInfo()
	return exePath, procName, winTitle
}

// foregroundAppInfo 返回当前前台激活窗口所属的 exe 路径、进程名、窗口标题与进程启动秒级时间戳。
func foregroundAppInfo() (exePath string, procName string, winTitle string, createdUnix int64) {
	hwnd, _, _ := procGetForegroundWindow.Call()
	if hwnd == 0 {
		return "", "", "", 0
	}
	var pid uint32
	_, _, _ = procGetWindowThreadPID.Call(hwnd, uintptr(unsafe.Pointer(&pid)))
	if pid == 0 {
		return "", "", "", 0
	}
	created, path, err := processInfo(pid)
	if err == nil {
		exePath = path
		if !created.IsZero() {
			createdUnix = created.Unix()
		}
	} else {
		exePath = queryExeByPID(pid)
	}
	if exePath == "" {
		return "", "", "", 0
	}
	procName = filepath.Base(exePath)

	if strings.EqualFold(procName, "ApplicationFrameHost.exe") {
		if childPID := resolveUWPChildPID(hwnd, pid); childPID != 0 {
			if cCreated, childExe, cErr := processInfo(childPID); cErr == nil && childExe != "" {
				exePath = childExe
				procName = filepath.Base(childExe)
				if !cCreated.IsZero() {
					createdUnix = cCreated.Unix()
				}
			} else if childExe := queryExeByPID(childPID); childExe != "" {
				exePath = childExe
				procName = filepath.Base(childExe)
			}
		}
	}

	tlen, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if tlen > 0 && tlen <= 512 {
		buf := make([]uint16, tlen+1)
		n, _, _ := procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), tlen+1)
		if n > 0 {
			winTitle = strings.TrimSpace(windows.UTF16ToString(buf[:n]))
		}
	}
	return exePath, procName, winTitle, createdUnix
}

// ============================================================
// 全机五源程序目录预扫描（注册表已安装 + 开始菜单/桌面 + Steam 库 + 运行中 + 历史记录）
// 供独立「软件选择」页提前开关上传、修改分类、设置别名、一键加入 OLED 游戏监控。
// ============================================================

type CatalogAppItem struct {
	ID               string `json:"id"`                 // 归一化标识（如 chrome.exe 或 video:哔哩哔哩）
	Name             string `json:"name"`               // 当前展示名（含用户别名）
	RawName          string `json:"raw_name"`           // 原始识别名（不含用户别名）
	Process          string `json:"process"`            // 进程名或媒体标识
	Exe              string `json:"exe"`                // 完整路径（媒体虚拟项为空）
	Source           string `json:"source"`             // "steam" | "installed" | "running" | "history" | "media"
	AppID            string `json:"appid,omitempty"`    // Steam AppID
	Icon             string `json:"icon"`               // PNG Data URL
	IsMedia          bool   `json:"is_media"`           // 是否网页视频源
	AutoCategoryID   string `json:"auto_category_id"`   // 自动推导分类 ID
	CategoryID       string `json:"category_id"`        // 最终分类 ID
	CategoryName     string `json:"category_name"`      // 最终分类名称
	CategoryColorHex string `json:"category_color_hex"` // 分类颜色 Hex
	ManualCategory   bool   `json:"manual_category"`    // 是否用户手动改过分类
	AllowUpload      bool   `json:"allow_upload"`       // 当前是否允许上传到博客
	DefaultExcluded  bool   `json:"default_excluded"`   // 默认策略是否不上传（如系统与后台）
	Monitored        bool   `json:"monitored"`          // 是否已加入 ESP32 OLED 游戏监控库
	MonitorID        string `json:"monitor_id,omitempty"`
	OLEDDisplay      string `json:"oled_display,omitempty"`
	Running          bool   `json:"running"`
	TodaySeconds     int64  `json:"today_seconds"`
	Recent14dSeconds int64  `json:"recent_14d_seconds"`
}

type rawCatalogSeed struct {
	ID      string
	RawName string
	Process string
	Exe     string
	Source  string
	AppID   string
	IsMedia bool
}

var (
	catalogCacheMu   sync.Mutex
	catalogSeeds     []rawCatalogSeed
	catalogScannedAt time.Time
)

var registrySkipKeywords = []string{
	"redistributable", "visual c++", "microsoft .net", "windows sdk",
	"windows software development kit", "driver", "vulkan run time",
	"webview2", "click-to-run", "update for", "hotfix", "security update",
	"kb", "directx", "physx", "openal", "bonjour",
}

func cleanRegistryIconExe(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	// 处理 `"C:\Path\app.exe",0` 或 `C:\Path\app.exe,-101`
	if idx := strings.LastIndex(s, ","); idx > 0 {
		tail := strings.TrimSpace(s[idx+1:])
		isNum := len(tail) > 0
		for i, ch := range tail {
			if i == 0 && (ch == '-' || ch == '+') {
				continue
			}
			if ch < '0' || ch > '9' {
				isNum = false
				break
			}
		}
		if isNum {
			s = strings.TrimSpace(s[:idx])
		}
	}
	s = strings.Trim(s, `"' `)
	if idx := strings.Index(strings.ToLower(s), ".exe"); idx > 0 {
		s = s[:idx+4]
	}
	s = expandEnv(s)
	if !strings.EqualFold(filepath.Ext(s), ".exe") {
		return ""
	}
	if st, err := os.Stat(s); err == nil && !st.IsDir() {
		return s
	}
	return ""
}

func pickMainExeInInstallDir(dir string) string {
	d := strings.Trim(strings.TrimSpace(dir), `"' `)
	d = expandEnv(d)
	if d == "" {
		return ""
	}
	entries, err := os.ReadDir(d)
	if err != nil {
		return ""
	}
	var bestPath string
	var bestSize int64
	for _, ent := range entries {
		if ent.IsDir() || !strings.EqualFold(filepath.Ext(ent.Name()), ".exe") {
			continue
		}
		low := strings.ToLower(ent.Name())
		if isSystemNoiseProcess(low) {
			continue
		}
		skip := false
		for _, b := range exeBlocklist {
			if strings.Contains(low, b) {
				skip = true
				break
			}
		}
		if skip {
			continue
		}
		info, err := ent.Info()
		if err != nil {
			continue
		}
		if info.Size() > bestSize {
			bestSize = info.Size()
			bestPath = filepath.Join(d, ent.Name())
		}
	}
	return bestPath
}

func listRegistryInstalledApps(cfg *Config) []rawCatalogSeed {
	type regRoot struct {
		root registry.Key
		path string
	}
	roots := []regRoot{
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\Windows\CurrentVersion\Uninstall`},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall`},
	}

	seenExe := map[string]bool{}
	var out []rawCatalogSeed

	for _, rt := range roots {
		k, err := registry.OpenKey(rt.root, rt.path, registry.ENUMERATE_SUB_KEYS|registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		subNames, err := k.ReadSubKeyNames(-1)
		if err != nil {
			k.Close()
			continue
		}
		for _, sub := range subNames {
			sk, err := registry.OpenKey(k, sub, registry.QUERY_VALUE)
			if err != nil {
				continue
			}
			sysComp, _, _ := sk.GetIntegerValue("SystemComponent")
			dispName, _, _ := sk.GetStringValue("DisplayName")
			dispIcon, _, _ := sk.GetStringValue("DisplayIcon")
			instLoc, _, _ := sk.GetStringValue("InstallLocation")
			sk.Close()

			if sysComp == 1 {
				continue
			}
			dispName = strings.TrimSpace(dispName)
			if dispName == "" {
				continue
			}
			lowDisp := strings.ToLower(dispName)
			skip := false
			for _, kw := range registrySkipKeywords {
				if strings.Contains(lowDisp, kw) {
					skip = true
					break
				}
			}
			if skip {
				continue
			}

			exe := cleanRegistryIconExe(dispIcon)
			if exe != "" {
				lowProc := strings.ToLower(filepath.Base(exe))
				for _, b := range exeBlocklist {
					if strings.Contains(lowProc, b) {
						exe = ""
						break
					}
				}
			}
			if exe == "" && instLoc != "" {
				exe = pickMainExeInInstallDir(instLoc)
			}
			if exe == "" {
				continue
			}

			np := normPath(exe)
			if np == "" || seenExe[np] {
				continue
			}
			proc := filepath.Base(exe)
			if isSystemNoiseProcess(proc) {
				continue
			}
			seenExe[np] = true

			rawName := dispName
			// 若注册表名带冗长版本号，优先看内置中文友好字典
			if builtin, ok := builtinFriendlyAppNames[strings.ToLower(proc)]; ok {
				rawName = builtin
			} else if cfg != nil && len([]rune(rawName)) > 36 {
				if peName := friendlyNameForExe(exe, proc, nil); peName != "" && len([]rune(peName)) < len([]rune(rawName)) {
					rawName = peName
				}
			}

			out = append(out, rawCatalogSeed{
				ID:      strings.ToLower(proc),
				RawName: rawName,
				Process: proc,
				Exe:     exe,
				Source:  "installed",
			})
		}
		k.Close()
	}
	return out
}

// ScanCatalogApps 聚合本机全部可管理的软件与游戏列表：
// - forceRefresh=false 时复用内存已扫描种子，毫秒级投影最新规则（上传开关/分类/别名/实时运行态/时长）；
// - forceRefresh=true 时重新执行 Steam 库 + 开始菜单/桌面 + 注册表 Uninstall 完整扫描并预热磁盘图标缓存。
func ScanCatalogApps(forceRefresh bool) []CatalogAppItem {
	cfg, err := LoadConfig()
	if err != nil {
		cfg = defaultConfig()
	}

	catalogCacheMu.Lock()
	needScan := forceRefresh || len(catalogSeeds) == 0 || time.Since(catalogScannedAt) > 15*time.Minute
	var seeds []rawCatalogSeed
	if !needScan {
		seeds = make([]rawCatalogSeed, len(catalogSeeds))
		copy(seeds, catalogSeeds)
	}
	catalogCacheMu.Unlock()

	if needScan {
		byID := map[string]rawCatalogSeed{}
		upsert := func(s rawCatalogSeed, overwrite bool) {
			id := strings.ToLower(strings.TrimSpace(s.ID))
			if id == "" {
				return
			}
			s.ID = id
			prev, exists := byID[id]
			if !exists {
				byID[id] = s
				return
			}
			if overwrite {
				if s.Exe == "" {
					s.Exe = prev.Exe
				}
				if s.AppID == "" {
					s.AppID = prev.AppID
				}
				byID[id] = s
			} else {
				if prev.Exe == "" && s.Exe != "" {
					prev.Exe = s.Exe
				}
				if prev.AppID == "" && s.AppID != "" {
					prev.AppID = s.AppID
				}
				if (prev.RawName == "" || strings.EqualFold(prev.RawName, prev.Process)) && s.RawName != "" {
					prev.RawName = s.RawName
				}
				byID[id] = prev
			}
		}

		// 1. 开始菜单与桌面快捷方式
		for _, d := range ListInstalledDesktopApps(cfg) {
			proc := d.Process
			if proc == "" && d.Exe != "" {
				proc = filepath.Base(d.Exe)
			}
			upsert(rawCatalogSeed{
				ID:      strings.ToLower(proc),
				RawName: d.Title,
				Process: proc,
				Exe:     d.Exe,
				Source:  "installed",
			}, false)
		}

		// 2. 注册表 Uninstall 已安装程序
		for _, r := range listRegistryInstalledApps(&cfg) {
			upsert(r, false)
		}

		// 3. 本机所有 Steam 游戏库（覆盖同名普通条目，保留精准游戏名与 AppID）
		for _, st := range ListInstalledSteamGames(cfg) {
			proc := st.Process
			if proc == "" && st.Exe != "" {
				proc = filepath.Base(st.Exe)
			}
			upsert(rawCatalogSeed{
				ID:      strings.ToLower(proc),
				RawName: st.Title,
				Process: proc,
				Exe:     st.Exe,
				Source:  "steam",
				AppID:   st.AppID,
			}, true)
		}

		seeds = make([]rawCatalogSeed, 0, len(byID))
		exePaths := make([]string, 0, len(byID))
		for _, v := range byID {
			seeds = append(seeds, v)
			if v.Exe != "" {
				exePaths = append(exePaths, v.Exe)
			}
		}
		warmIconDataURLs(exePaths)

		catalogCacheMu.Lock()
		catalogSeeds = make([]rawCatalogSeed, len(seeds))
		copy(catalogSeeds, seeds)
		catalogScannedAt = time.Now()
		catalogCacheMu.Unlock()
	}

	// 动态合并：1) 已添加 OLED 监控游戏  2) 当前正在运行的桌面窗口程序  3) 历史每日统计出现过的软件与网页视频源
	merged := make(map[string]rawCatalogSeed, len(seeds)+32)
	for _, s := range seeds {
		merged[s.ID] = s
	}

	// 正在运行程序索引
	runningSet := map[string]bool{}
	for _, runApp := range ListRunningApps(cfg) {
		proc := runApp.Process
		if proc == "" && runApp.Exe != "" {
			proc = filepath.Base(runApp.Exe)
		}
		id := strings.ToLower(strings.TrimSpace(proc))
		if id == "" {
			continue
		}
		runningSet[id] = true
		if prev, ok := merged[id]; !ok {
			merged[id] = rawCatalogSeed{
				ID:      id,
				RawName: runApp.Title,
				Process: proc,
				Exe:     runApp.Exe,
				Source:  "running",
			}
		} else if prev.Exe == "" && runApp.Exe != "" {
			prev.Exe = runApp.Exe
			merged[id] = prev
		}
	}

	// OLED 监控游戏索引（支持同引擎多部作品，如多部 SiglusEngine_CHS.exe / AdvHD.exe 独立展示）
	cfgProcCounts := map[string]int{}
	for _, g := range cfg.Games {
		p := g.Process
		if p == "" && g.Exe != "" {
			p = filepath.Base(g.Exe)
		}
		low := strings.ToLower(strings.TrimSpace(p))
		if low != "" {
			cfgProcCounts[low]++
		}
	}

	monitorByKey := map[string]Game{}
	for _, g := range cfg.Games {
		proc := g.Process
		if proc == "" && g.Exe != "" {
			proc = filepath.Base(g.Exe)
		}
		lowProc := strings.ToLower(strings.TrimSpace(proc))
		if lowProc == "" {
			continue
		}
		id := lowProc
		if cfgProcCounts[lowProc] > 1 && g.ID != "" {
			id = lowProc + "#" + g.ID
		}
		monitorByKey[id] = g
		rawTitle := strings.TrimSpace(g.BlogName)
		if rawTitle == "" {
			rawTitle = g.Display
		}
		src := g.Source
		if src == "" {
			src = "exe"
		}
		if prev, ok := merged[id]; !ok {
			merged[id] = rawCatalogSeed{
				ID:      id,
				RawName: rawTitle,
				Process: proc,
				Exe:     g.Exe,
				Source:  src,
				AppID:   g.AppID,
			}
		} else {
			if prev.Exe == "" && g.Exe != "" {
				prev.Exe = g.Exe
			}
			if prev.AppID == "" && g.AppID != "" {
				prev.AppID = g.AppID
			}
			if g.BlogName != "" {
				prev.RawName = g.BlogName
			}
			merged[id] = prev
		}
	}
	// 移除已被拆分为 proc#gameID 的裸同名种子，避免列表重复出现一条孤立的「SiglusEngine_CHS.exe」
	for lowProc, cnt := range cfgProcCounts {
		if cnt > 1 {
			delete(merged, lowProc)
		}
	}

	// 读取今日与近 14 天历史使用时长及历史软件/视频源
	todayStr := todayKey(time.Now())
	cutoff14 := todayKey(time.Now().AddDate(0, 0, -13))
	todaySecByID := map[string]int64{}
	recent14SecByID := map[string]int64{}

	usageMu.Lock()
	for dayKey, day := range usageStore.Days {
		if day == nil {
			continue
		}
		isToday := dayKey == todayStr
		in14 := dayKey >= cutoff14 && dayKey <= todayStr
		for _, rec := range day.Apps {
			id := strings.ToLower(strings.TrimSpace(rec.ID))
			if id == "" {
				continue
			}
			targetKey := id
			if _, hasExact := monitorByKey[id]; !hasExact {
				if idx := strings.IndexByte(targetKey, '#'); idx > 0 {
					targetKey = targetKey[:idx]
				}
			}
			if isToday {
				todaySecByID[targetKey] += rec.Seconds
			}
			if in14 {
				recent14SecByID[targetKey] += rec.Seconds
			}
			if _, exists := merged[targetKey]; !exists && cfgProcCounts[targetKey] <= 1 {
				src := "history"
				proc := targetKey
				if rec.IsMedia || strings.HasPrefix(targetKey, "video:") {
					src = "media"
				}
				merged[targetKey] = rawCatalogSeed{
					ID:      targetKey,
					RawName: rec.Name,
					Process: proc,
					Exe:     rec.Exe,
					Source:  src,
					IsMedia: rec.IsMedia || strings.HasPrefix(targetKey, "video:"),
				}
			} else if prev, ok := merged[targetKey]; ok && prev.Exe == "" && rec.Exe != "" {
				prev.Exe = rec.Exe
				merged[targetKey] = prev
			}
		}
	}
	usageMu.Unlock()

	// 预热任何新增的未缓存图标
	extraIcons := make([]string, 0, 16)
	for _, s := range merged {
		if s.Exe != "" {
			extraIcons = append(extraIcons, s.Exe)
		}
	}
	warmIconDataURLs(extraIcons)

	// 投影分类、别名、上传权限（排序与 allowUpload 解耦，保持开关时列表行绝不乱跳！）
	out := make([]CatalogAppItem, 0, len(merged))
	for _, s := range merged {
		rawName := strings.TrimSpace(s.RawName)
		if rawName == "" {
			if s.Exe != "" {
				rawName = friendlyNameForExe(s.Exe, s.Process, nil)
			} else {
				rawName = s.Process
			}
		}
		displayName := rawName
		if alias, ok := cfg.AppAliases[s.ID]; ok && strings.TrimSpace(alias) != "" {
			displayName = strings.TrimSpace(alias)
		}

		cat, autoCatID, isManual := resolveAppCategoryDetail(s.ID, displayName, &cfg, s.IsMedia)
		allow := isRecordAllowedToUploadWithCat(s.ID, cat, cfg)

		icon := ""
		if s.Exe != "" {
			icon = iconDataURL(s.Exe)
		}

		monGame, isMon := monitorByKey[s.ID]
		monID := ""
		oledDisp := ""
		if isMon {
			monID = monGame.ID
			oledDisp = monGame.Display
		}

		out = append(out, CatalogAppItem{
			ID:               s.ID,
			Name:             displayName,
			RawName:          rawName,
			Process:          s.Process,
			Exe:              s.Exe,
			Source:           s.Source,
			AppID:            s.AppID,
			Icon:             icon,
			IsMedia:          s.IsMedia,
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
			Running:          runningSet[s.ID],
			TodaySeconds:     todaySecByID[s.ID],
			Recent14dSeconds: recent14SecByID[s.ID],
		})
	}

	// 稳定排序：今日时长降序 -> 近14天时长降序 -> 运行中优先 -> 已监控优先 -> 名称字母序（彻底不包含 AllowUpload，开关不跳行）
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].TodaySeconds != out[j].TodaySeconds {
			return out[i].TodaySeconds > out[j].TodaySeconds
		}
		if out[i].Recent14dSeconds != out[j].Recent14dSeconds {
			return out[i].Recent14dSeconds > out[j].Recent14dSeconds
		}
		if out[i].Running != out[j].Running {
			return out[i].Running
		}
		if out[i].Monitored != out[j].Monitored {
			return out[i].Monitored
		}
		return strings.ToLower(out[i].RawName) < strings.ToLower(out[j].RawName)
	})

	return out
}
