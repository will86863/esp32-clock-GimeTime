package main

import (
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/windows/registry"
)

// ============================================================
// Steam 快捷方式解析
//
// 能力边界（已在本机实测确认）：
//   .url → appid        100% 可靠（正则取 steam://rungameid/<id>）
//   appid → 游戏名       100% 可靠（appmanifest_<id>.acf 的 "name"）
//   appid → 安装目录     100% 可靠（appmanifest 的 "installdir" + libraryfolders.vdf 多库）
//   appid → exe 文件名   本地无权威来源（appinfo.vdf 是复杂二进制 VDF，不做解析）
//                        → 扫安装目录列候选，交给用户手动确认（用户已确认此方案）
//
// 额外：注册表 HKCU\Software\Valve\Steam\RunningAppID 是 Steam 自己维护的
// 「当前正在运行的游戏」，100% 准确，用作兜底校验。
// ============================================================

// SteamGame appmanifest 里能拿到的信息。
type SteamGame struct {
	AppID      string `json:"appid"`
	Name       string `json:"name"`
	InstallDir string `json:"installdir"`
	LibPath    string `json:"libpath"`    // 该游戏所在的 Steam 库根目录
	FullPath   string `json:"fullpath"`   // common\<installdir> 的绝对路径
	Installed  bool   `json:"installed"`
}

// ExeCandidate 安装目录里的候选 exe。
type ExeCandidate struct {
	Path      string `json:"path"`
	Name      string `json:"name"`
	Size      int64  `json:"size"`
	SizeText  string `json:"sizetext"`
	Icon      string `json:"icon"`      // data URL（PNG），可能为空
	Preferred bool   `json:"preferred"` // 启发式推荐
	Reason    string `json:"reason"`    // 推荐/排除理由
}

var reRunningAppID = regexp.MustCompile(`(?i)steam://rungameid/(\d+)`)

// ParseSteamURL 从 .url 内容里取 appid。
func ParseSteamURL(content string) string {
	m := reRunningAppID.FindStringSubmatch(content)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// steamRoot 返回 Steam 安装目录。
func steamRoot() string {
	// 优先注册表（HKCU 的 SteamPath 最常见）
	if k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("SteamPath"); err == nil && v != "" {
			return filepath.Clean(strings.ReplaceAll(v, "/", `\`))
		}
	}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k.Close()
		if v, _, err := k.GetStringValue("InstallPath"); err == nil && v != "" {
			return filepath.Clean(v)
		}
	}
	for _, p := range []string{
		`C:\Program Files (x86)\Steam`,
		`C:\Program Files\Steam`,
		`D:\Steam`,
	} {
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			return p
		}
	}
	return ""
}

// steamLibraries 返回所有 Steam 库根目录（含主库），顺序去重。
//
// 解析 libraryfolders.vdf 的 "path" 字段；老格式是纯路径值，
// 新格式是 path 子键，两种都要兼容。
func steamLibraries() []string {
	root := steamRoot()
	if root == "" {
		return nil
	}
	libs := []string{root}
	seen := map[string]bool{strings.ToLower(root): true}

	vdf := filepath.Join(root, "steamapps", "libraryfolders.vdf")
	data, err := os.ReadFile(vdf)
	if err != nil {
		return libs
	}
	// 抓所有 "path" 的字符串值，以及老格式下直接当值的盘符路径
	for _, m := range regexp.MustCompile(`"path"\s+"([^"]+)"`).FindAllStringSubmatch(string(data), -1) {
		p := filepath.Clean(strings.ReplaceAll(m[1], `\\`, `\`))
		if !seen[strings.ToLower(p)] {
			seen[strings.ToLower(p)] = true
			libs = append(libs, p)
		}
	}
	for _, m := range regexp.MustCompile(`"(\d+)"\s+"([A-Za-z]:[^"]+)"`).FindAllStringSubmatch(string(data), -1) {
		p := filepath.Clean(strings.ReplaceAll(m[2], `\\`, `\`))
		if !seen[strings.ToLower(p)] {
			seen[strings.ToLower(p)] = true
			libs = append(libs, p)
		}
	}
	return libs
}

// findAppManifest 在所有库里找 appmanifest_<appid>.acf。
func findAppManifest(appid string) (*SteamGame, bool) {
	for _, lib := range steamLibraries() {
		p := filepath.Join(lib, "steamapps", "appmanifest_"+appid+".acf")
		data, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		g := &SteamGame{AppID: appid, LibPath: lib, Installed: true}
		if m := regexp.MustCompile(`"name"\s+"([^"]*)"`).FindStringSubmatch(string(data)); len(m) > 1 {
			g.Name = m[1]
		}
		if m := regexp.MustCompile(`"installdir"\s+"([^"]*)"`).FindStringSubmatch(string(data)); len(m) > 1 {
			g.InstallDir = m[1]
		}
		if g.InstallDir != "" {
			g.FullPath = filepath.Join(lib, "steamapps", "common", g.InstallDir)
			if st, err := os.Stat(g.FullPath); err != nil || !st.IsDir() {
				g.Installed = false
			}
		}
		return g, true
	}
	return nil, false
}

// LookupSteamApp 按 appid 查 Steam 游戏信息。
func LookupSteamApp(appid string) *SteamGame {
	if g, ok := findAppManifest(appid); ok {
		return g
	}
	return &SteamGame{AppID: appid, Installed: false}
}

// RunningAppID 返回 Steam 当前正在运行的 appid（"0" 或空表示没有）。
func RunningAppID() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam\ActiveProcess`, registry.QUERY_VALUE)
	if err == nil {
		defer k.Close()
		if v, _, err := k.GetIntegerValue("ActiveUser"); err == nil && v == 0 {
			// ActiveUser=0 表示未登录，继续尝试下面
		}
		if v, _, err := k.GetIntegerValue("AppId"); err == nil {
			if v > 0 {
				return strconv.FormatUint(uint64(v), 10)
			}
		}
	}
	// 备用位置
	if k2, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam`, registry.QUERY_VALUE); err == nil {
		defer k2.Close()
		if v, _, err := k2.GetIntegerValue("RunningAppID"); err == nil && v > 0 {
			return strconv.FormatUint(uint64(v), 10)
		}
	}
	return ""
}

// exeBlocklist 明确不是游戏主程序的辅助/崩溃收集/安装组件关键字（小写匹配）。
var exeBlocklist = []string{
	"unins", "uninst", "setup", "installer", "vcredist", "vc_redist",
	"dxsetup", "directx", "dotnet", "crashhandler", "crashreport",
	"crashpad", "unitycrashhandler", "ue4prereq", "ueprereq", "prereq",
	"report", "updater", "update.exe", "patcher", "launcher_installer",
	"easyanticheat", "eac_", "battleye", "be_", "steamerrorreporter",
	"notification_helper", "touchup", "helper.exe", "zfgamebrowser",
	"cef_process", "webhelper", "elevate.exe", "7z.exe",
	"moduploader", "sceneeditor", "unittest",
}

// launcherNameKeywords 启动器/引导壳常见文件名关键字（优先级低于真实游戏主程序）。
var launcherNameKeywords = []string{
	"launcher", "launch.exe", "bootstrap", "start.exe", "starter",
	"play.exe", "autorun", "config.exe", "settings.exe", "leproc",
}

// isAuxiliaryNoiseExe 判断是否为安装器/崩溃上报/内嵌浏览器等绝不该算作游戏本体的辅助进程。
func isAuxiliaryNoiseExe(exeNameOrPath string) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exeNameOrPath)))
	if base == "" || isSystemNoiseProcess(base) {
		return true
	}
	for _, b := range exeBlocklist {
		if strings.Contains(base, b) {
			return true
		}
	}
	return false
}

// isLikelyLauncherExe 判断一个 exe 是否像是启动器或极小的 Unreal/Unity 引导壳。
func isLikelyLauncherExe(exePath string, fileSize int64) bool {
	base := strings.ToLower(filepath.Base(strings.TrimSpace(exePath)))
	if base == "" {
		return false
	}
	for _, kw := range launcherNameKeywords {
		if strings.Contains(base, kw) {
			return true
		}
	}
	if fileSize <= 0 && exePath != "" {
		if st, err := os.Stat(exePath); err == nil && !st.IsDir() {
			fileSize = st.Size()
		}
	}
	// Galgame 汉化补丁注入壳 / 小体积引导器（例如 360KB 的 SiglusEngine_CHS.exe 同目录旁有 8.5MB 的 SiglusEngine.exe）：
	// 当自身体积 < 1.5MB 且同文件夹内存在 >= 2MB 且体积至少大 4 倍的非辅助主程序时，判定为引导/注入启动器
	if fileSize > 0 && fileSize < 1536*1024 && exePath != "" {
		dir := filepath.Dir(exePath)
		if entries, err := os.ReadDir(dir); err == nil {
			for _, e := range entries {
				if e.IsDir() || !strings.EqualFold(filepath.Ext(e.Name()), ".exe") {
					continue
				}
				if strings.EqualFold(e.Name(), base) || isAuxiliaryNoiseExe(e.Name()) {
					continue
				}
				if info, ierr := e.Info(); ierr == nil {
					if info.Size() >= 2*1024*1024 && info.Size() >= fileSize*4 {
						return true
					}
				}
			}
		}
	}
	// Unreal Engine 根目录常见 100KB~600KB 的同名 Bootstrapper，真正主程序在 Binaries\Win64\*-Shipping.exe
	if fileSize > 0 && fileSize < 750*1024 {
		dir := filepath.Dir(exePath)
		if st, err := os.Stat(filepath.Join(dir, "Engine")); err == nil && st.IsDir() {
			return true
		}
		entries, _ := os.ReadDir(dir)
		for _, e := range entries {
			if e.IsDir() {
				if st, err := os.Stat(filepath.Join(dir, e.Name(), "Binaries")); err == nil && st.IsDir() {
					return true
				}
			}
		}
	}
	return false
}

// exePreferredKeywords 更像主程序的关键字（小写匹配）。
var exePreferredKeywords = []string{"shipping", "win64", "game", "client", "x64", "start", "play"}

// ScanDirExeCandidates 扫描任意游戏根目录下的所有候选主程序 exe（支持深度 4，自动把真实游戏本体排在启动器/引导壳前面）。
func ScanDirExeCandidates(rootDir string, limit int) []ExeCandidate {
	rootDir = strings.TrimSpace(rootDir)
	if rootDir == "" {
		return nil
	}
	if st, err := os.Stat(rootDir); err != nil || !st.IsDir() {
		return nil
	}
	if limit <= 0 {
		limit = 20
	}

	type scoredCand struct {
		cand       ExeCandidate
		isLauncher bool
		score      int64
	}

	var scored []scoredCand
	_ = filepath.Walk(rootDir, func(p string, info os.FileInfo, err error) error {
		if err != nil {
			return nil
		}
		if info.IsDir() {
			base := strings.ToLower(info.Name())
			if base == "redist" || base == "redistributables" || base == "_commonredist" ||
				base == "directx" || base == "dotnet" || base == "vcredist" ||
				base == "installer" || base == "support" || base == "crashreportclient" ||
				base == "prereq" || base == "mono" || base == "MonoBleedingEdge" {
				return filepath.SkipDir
			}
			rel, _ := filepath.Rel(rootDir, p)
			if strings.Count(rel, string(os.PathSeparator)) > 4 {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.EqualFold(filepath.Ext(p), ".exe") {
			return nil
		}
		rel, _ := filepath.Rel(rootDir, p)
		if strings.Count(rel, string(os.PathSeparator)) > 4 {
			return nil
		}

		lower := strings.ToLower(filepath.Base(p))
		lowRel := strings.ToLower(rel)
		if strings.Contains(lowRel, `engine\binaries`) || strings.Contains(lowRel, `engine\extras`) {
			return nil
		}

		blocked := ""
		for _, b := range exeBlocklist {
			if strings.Contains(lower, b) {
				blocked = b
				break
			}
		}

		launcher := isLikelyLauncherExe(p, info.Size())
		cand := ExeCandidate{
			Path:     p,
			Name:     filepath.Base(p),
			Size:     info.Size(),
			SizeText: humanSize(info.Size()),
		}

		var sc int64
		if blocked != "" {
			cand.Preferred = false
			cand.Reason = "辅助/安装组件（" + blocked + "）"
			sc = -1_000_000_000
		} else if launcher {
			cand.Preferred = false
			cand.Reason = "启动器 / 引导程序（建议优先选下方游戏本体）"
			sc = info.Size() / 10
		} else {
			cand.Preferred = true
			cand.Reason = "推荐游戏主程序"
			sc = 100_000_000 + info.Size()
			if strings.Contains(lower, "shipping") {
				cand.Reason = "Unreal 引擎游戏本体（Shipping）"
				sc += 500_000_000
			} else if strings.Contains(lowRel, `binaries\win64`) {
				cand.Reason = "Win64 游戏本体"
				sc += 250_000_000
			} else {
				for _, e := range []string{"unityplayer.dll", "gameassembly.dll"} {
					if _, err := os.Stat(filepath.Join(filepath.Dir(p), e)); err == nil {
						cand.Reason = "Unity 引擎游戏本体"
						sc += 400_000_000
						break
					}
				}
			}
		}

		scored = append(scored, scoredCand{
			cand:       cand,
			isLauncher: launcher,
			score:      sc,
		})
		return nil
	})

	// 若目录里只有启动器没有其它主程序，把第一个启动器标回 Preferred
	hasPreferred := false
	for _, s := range scored {
		if s.cand.Preferred {
			hasPreferred = true
			break
		}
	}
	if !hasPreferred {
		for i := range scored {
			if scored[i].isLauncher {
				scored[i].cand.Preferred = true
				scored[i].score += 100_000_000
				break
			}
		}
	}

	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].cand.Preferred != scored[j].cand.Preferred {
			return scored[i].cand.Preferred
		}
		return scored[i].score > scored[j].score
	})

	var picked []ExeCandidate
	for _, s := range scored {
		if s.cand.Preferred && len(picked) < limit {
			picked = append(picked, s.cand)
		}
	}
	for _, s := range scored {
		if !s.cand.Preferred && len(picked) < limit {
			picked = append(picked, s.cand)
		}
	}

	iconPaths := make([]string, 0, len(picked))
	for _, c := range picked {
		iconPaths = append(iconPaths, c.Path)
	}
	warmIconDataURLs(iconPaths)
	for i := range picked {
		picked[i].Icon = iconDataURL(picked[i].Path)
	}
	return picked
}

// ListExeCandidates 扫描 Steam 游戏安装目录，列出候选 exe（含大小与图标）。
func ListExeCandidates(game *SteamGame, limit int) []ExeCandidate {
	if game == nil || game.FullPath == "" || !game.Installed {
		return nil
	}
	return ScanDirExeCandidates(game.FullPath, limit)
}

// humanSize 人类可读体积。
func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return itoa(n) + " B"
	}
	div, exp := int64(unit), 0
	for m := n / unit; m >= unit; m /= unit {
		div *= unit
		exp++
	}
	val := float64(n) / float64(div)
	// 保留一位小数
	whole := int64(val)
	frac := int64((val - float64(whole)) * 10)
	suffix := []string{"KB", "MB", "GB", "TB"}[exp]
	if exp >= 2 {
		return itoa(whole) + "." + itoa(frac) + " " + suffix
	}
	return itoa(whole) + " " + suffix
}

// ============================================================
// 本机 Steam 家庭共享组（FamilyGroup）自动识别
// 从 Steam\userdata\<accountid>\config\localconfig.vdf 提取家庭组名与成员 SteamID64
// ============================================================

const steamID64Base uint64 = 76561197960265728

type SteamFamilyInfo struct {
	GroupID        string   `json:"groupId,omitempty"`
	GroupName      string   `json:"groupName,omitempty"`
	MemberSteamIDs []string `json:"memberSteamIds,omitempty"`
}

var (
	reFamilyGroupID   = regexp.MustCompile(`"groupid"\s+"(\d+)"`)
	reFamilyGroupName = regexp.MustCompile(`"name"\s+"([^"]*)"`)
	reFamilyAccountID = regexp.MustCompile(`"accountid"\s+"(\d+)"`)

	familyCacheMu sync.Mutex
	familyCached  *SteamFamilyInfo
	familyCacheAt time.Time
)

func extractVDFSection(raw, key string) string {
	idx := strings.Index(raw, `"`+key+`"`)
	if idx < 0 {
		return ""
	}
	rest := raw[idx+len(key)+2:]
	openIdx := strings.IndexByte(rest, '{')
	if openIdx < 0 {
		return ""
	}
	depth := 0
	inQuote := false
	escaped := false
	for i := openIdx; i < len(rest); i++ {
		ch := rest[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' && inQuote {
			escaped = true
			continue
		}
		if ch == '"' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '{' {
			depth++
		} else if ch == '}' {
			depth--
			if depth == 0 {
				return rest[openIdx : i+1]
			}
		}
	}
	return ""
}

func parseSteamFamilyGroupFromVDF(raw string) *SteamFamilyInfo {
	sec := extractVDFSection(raw, "FamilyGroup")
	if sec == "" {
		return nil
	}
	info := &SteamFamilyInfo{}
	if m := reFamilyGroupID.FindStringSubmatch(sec); len(m) > 1 {
		info.GroupID = strings.TrimSpace(m[1])
	}
	// 取 members 块之前的顶层 name，防止匹配到其他子字段
	headerPart := sec
	if memIdx := strings.Index(sec, `"members"`); memIdx > 0 {
		headerPart = sec[:memIdx]
	}
	if m := reFamilyGroupName.FindStringSubmatch(headerPart); len(m) > 1 {
		info.GroupName = strings.TrimSpace(m[1])
	}
	membersSec := extractVDFSection(sec, "members")
	if membersSec == "" {
		membersSec = sec
	}
	seen := map[string]bool{}
	for _, m := range reFamilyAccountID.FindAllStringSubmatch(membersSec, -1) {
		if len(m) < 2 {
			continue
		}
		acct, err := strconv.ParseUint(m[1], 10, 64)
		if err != nil || acct == 0 {
			continue
		}
		sid64 := strconv.FormatUint(steamID64Base+acct, 10)
		if !seen[sid64] {
			seen[sid64] = true
			info.MemberSteamIDs = append(info.MemberSteamIDs, sid64)
		}
	}
	if len(info.MemberSteamIDs) == 0 {
		return nil
	}
	return info
}

func activeSteamAccountID() string {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Valve\Steam\ActiveProcess`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("ActiveUser")
	if err != nil || v == 0 {
		return ""
	}
	return strconv.FormatUint(uint64(v), 10)
}

func ReadLocalSteamFamilyGroup() *SteamFamilyInfo {
	root := steamRoot()
	if root == "" {
		return nil
	}
	udRoot := filepath.Join(root, "userdata")
	entries, err := os.ReadDir(udRoot)
	if err != nil {
		return nil
	}

	activeID := activeSteamAccountID()
	type candidate struct {
		path    string
		modTime time.Time
		active  bool
	}
	var cands []candidate
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if _, err := strconv.ParseUint(name, 10, 64); err != nil {
			continue
		}
		cfgPath := filepath.Join(udRoot, name, "config", "localconfig.vdf")
		st, err := os.Stat(cfgPath)
		if err != nil || st.IsDir() {
			continue
		}
		cands = append(cands, candidate{
			path:    cfgPath,
			modTime: st.ModTime(),
			active:  activeID != "" && name == activeID,
		})
	}
	sort.Slice(cands, func(i, j int) bool {
		if cands[i].active != cands[j].active {
			return cands[i].active
		}
		return cands[i].modTime.After(cands[j].modTime)
	})

	for _, c := range cands {
		data, err := os.ReadFile(c.path)
		if err != nil {
			continue
		}
		if info := parseSteamFamilyGroupFromVDF(string(data)); info != nil {
			return info
		}
	}
	return nil
}

func cachedSteamFamilyGroup() *SteamFamilyInfo {
	familyCacheMu.Lock()
	defer familyCacheMu.Unlock()
	if !familyCacheAt.IsZero() && time.Since(familyCacheAt) < 10*time.Minute {
		return familyCached
	}
	familyCached = ReadLocalSteamFamilyGroup()
	familyCacheAt = time.Now()
	return familyCached
}
