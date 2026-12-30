package main

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
)

// ============================================================
// 快捷方式解析（纯解析，不碰 COM）
//
// .lnk 的二进制格式（MS-SHLLINK）里有多个字段可能带目标路径：
//   - LinkInfo 结构里的 LocalBasePath（ANSI，系统代码页）
//   - LinkInfo 里的 LocalBasePathUnicode（UTF-16LE）
//   - StringData 里的 RELATIVE_PATH / WORKING_DIR
//
// 实测：中文路径 .lnk 的 UTF-16LE 字段是完整的，
// 而 ANSI 字段才是 GBK —— 所以我们优先找 UTF-16LE 明文，
// 完全不依赖系统代码页，也不需要 COM。
//
// 为什么放弃 COM IShellLink：手写 vtable 调用在本机反复触发
// PC=0x0 访问冲突（不同 Windows 版本的接口实现不一致），
// 而纯解析无外部依赖、可测试、不会崩。
// ============================================================

// lnkCandidate 从 .lnk 里提取到的一个候选目标路径。
type lnkCandidate struct {
	Path  string
	Score int // 越高越可信
}

// resolveLnk 解析 .lnk 的目标路径。
//
// 优先走 COM（系统实现，中文/相对路径/MSI 广告快捷方式都能正确处理），
// 只有在 COM 不可用时才退回纯二进制解析（兜底，可能拿不到中文路径）。
func resolveLnk(lnkPath string) (string, error) {
	// ---- 首选：COM IShellLinkW ----
	if p, err := resolveLnkCOM(lnkPath); err == nil && p != "" {
		return expandEnv(p), nil
	}

	// ---- 兜底：纯二进制解析 ----
	return resolveLnkRaw(lnkPath)
}

// resolveLnkRaw 纯二进制解析（不依赖 COM）。
func resolveLnkRaw(lnkPath string) (string, error) {
	data, err := os.ReadFile(lnkPath)
	if err != nil {
		return "", err
	}
	if len(data) < 0x4C {
		return "", fmt.Errorf("文件太小，不是有效的快捷方式")
	}
	// HeaderSize 必须是 0x4C，CLSID 必须是 00021401-0000-0000-C000-000000000046
	if u32(data, 0) != 0x4C {
		return "", fmt.Errorf("不是有效的 .lnk（头长度不符）")
	}
	if u32(data, 4) != 0x00021401 {
		return "", fmt.Errorf("不是有效的 .lnk（CLSID 不符）")
	}

	cands := collectLnkPaths(data)
	if len(cands) == 0 {
		return "", fmt.Errorf("没有从快捷方式里找到目标路径")
	}

	// 先按分数排序，再优先返回「文件真实存在」的那个。
	// 为什么必须校验存在性：碎片拼接会产生形如
	// "D:\Q]9,\Program Files\..." 的假路径（二进制噪声被当成路径段），
	// 只有真实存在的文件才可信。
	sort.SliceStable(cands, func(i, j int) bool { return cands[i].Score > cands[j].Score })

	for _, c := range cands {
		p := expandEnv(c.Path)
		if p == "" {
			continue
		}
		// 必须是绝对路径：.lnk 里常有 "\r11_sc_beta.exe" 这种相对碎片，
		// os.Stat 会相对当前工作目录去解析，可能"碰巧存在"而误判为有效。
		if !isAbsPath(p) {
			continue
		}
		if st, err := os.Stat(p); err == nil && !st.IsDir() {
			return p, nil
		}
	}
	// 都不存在时退回「最高分的绝对路径」作线索
	for _, c := range cands {
		p := expandEnv(c.Path)
		if p != "" && isAbsPath(p) {
			return p, nil
		}
	}
	return "", fmt.Errorf("快捷方式里的目标路径不是有效的绝对路径（可能已失效）")
}

// isAbsPath 判断是否为绝对路径（盘符或 UNC）。
func isAbsPath(p string) bool {
	if strings.HasPrefix(p, `\\`) { // UNC
		return true
	}
	if len(p) >= 3 && p[1] == ':' && (p[2] == '\\' || p[2] == '/') {
		return isASCIILetter(p[0])
	}
	return false
}

func isASCIILetter(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// collectLnkPaths 扫描 .lnk 二进制，收集所有看起来像路径的字符串。
func collectLnkPaths(data []byte) []lnkCandidate {
	var out []lnkCandidate

	// 1) UTF-16LE 字符串（最可靠：不受代码页影响）
	for _, s := range utf16Strings(data) {
		if looksLikeExePath(s) {
			out = append(out, lnkCandidate{Path: s, Score: 100})
		}
	}

	// 2) ANSI 字符串（GBK/系统代码页）作为兜底
	ansi := ansiStrings(data)
	for _, s := range ansi {
		if looksLikeExePath(s) {
			out = append(out, lnkCandidate{Path: s, Score: 60})
		}
	}

	// 3) 拼接被 NUL 切碎的路径片段。
	//    实测 Ubisoft Connect.lnk 把 "C:\" / "Program Files (x86)" / "Ubisoft" /
	//    "Ubisoft Game Launcher" / "UbisoftConnect.exe" 拆成独立字符串，
	//    需要按顺序拼回完整路径。
	for _, joined := range joinPathFragments(data) {
		if looksLikeExePath(joined) {
			out = append(out, lnkCandidate{Path: joined, Score: 90})
		}
	}

	return out
}

// joinPathFragments 尝试把被 NUL 分隔的路径片段拼成完整 exe 路径。
//
// 实测两种布局：
//
//	Ubisoft Connect.lnk（纯英文）：
//	  "C:\" | "Program Files (x86)" | "Ubisoft" | "Ubisoft Game Launcher" | "UbisoftConnect.exe"
//
//	r11.lnk（含中文目录）：
//	  "D:\" | <GBK 中文目录> | "REMEMB~1" | <GBK 中文> | "r11_sc_beta.exe"
//
// 关键：中文段是按系统代码页（GBK）存的，按 ASCII 扫会被当成不可打印字符截断，
// 所以要按 GBK 解码，把中文段也当一个合法路径段。
func joinPathFragments(data []byte) []string {
	type seg struct {
		text  string
		start int
		end   int
	}

	// 用 GBK 解码整段字节流（ASCII 与 GBK 兼容，纯英文不会受影响）
	gbk := make([]byte, len(data))
	copy(gbk, data)
	if dec, err := decodeGBK(data); err == nil {
		gbk = []byte(dec)
	}
	// 用与原字节流等长的表示来保证偏移一致：逐字节判断"是否路径字符"
	var segs []seg
	start := -1
	for i := 0; i <= len(data); i++ {
		ok := false
		if i < len(data) {
			c := data[i]
			// 可打印 ASCII，或 GBK 双字节高位（紧跟低字节一起纳入）
			ok = (c >= 0x20 && c < 0x7F) || c >= 0x81
		}
		if ok {
			if start < 0 {
				start = i
			}
		} else if start >= 0 {
			if i-start >= 2 {
				txt := decodeSegment(data[start:i])
				segs = append(segs, seg{text: txt, start: start, end: i})
			}
			start = -1
		}
	}

	var out []string
	for i := 0; i < len(segs); i++ {
		t := strings.TrimLeft(segs[i].text, `/\`)
		// 根片段：盘符 + 反斜杠，如 "D:\"
		if !isDriveRoot(t) {
			continue
		}

		cur := t
		for j := i + 1; j < len(segs) && j <= i+10; j++ {
			nx := segs[j].text
			// 段间可以隔开，但不能跨太远（同一 LinkInfo 结构内通常 < 260 字节）
			if segs[j].start-segs[j-1].end > 260 {
				break
			}
			if !strings.HasSuffix(cur, `\`) {
				cur += `\`
			}
			cur += nx
			if strings.HasSuffix(strings.ToLower(nx), ".exe") {
				break
			}
		}
		if strings.HasSuffix(strings.ToLower(cur), ".exe") {
			out = append(out, cur)
		}
	}
	return out
}

// decodeSegment 把一段原始字节按 GBK 解码（失败则退回原始 ASCII）。
func decodeSegment(b []byte) string {
	if dec, err := decodeGBK(b); err == nil && dec != "" {
		return dec
	}
	return string(b)
}

// isDriveRoot 判断是否形如 "C:\" 或 "C:"。
func isDriveRoot(s string) bool {
	if len(s) == 2 {
		return isAlpha(s[0]) && s[1] == ':'
	}
	if len(s) == 3 {
		return isAlpha(s[0]) && s[1] == ':' && (s[2] == '\\' || s[2] == '/')
	}
	return false
}

func isAlpha(b byte) bool {
	return (b >= 'A' && b <= 'Z') || (b >= 'a' && b <= 'z')
}

// utf16Strings 从字节流里扫出 UTF-16LE 字符串。
//
// 关键：不能只从偏移 0 按偶数步进。.lnk 里的 StringData 是变长结构，
// UTF-16 字段的起始字节可能落在奇数位（实测 r11.lnk 的完整路径就起于 offset 471）。
// 只扫偶数位会把它解成高低字节互换的乱码（"㩄䝜䵁…"）。
// 所以必须两种奇偶对齐各扫一遍。
func utf16Strings(data []byte) []string {
	var out []string
	for _, parity := range []int{0, 1} {
		var buf []uint16
		flush := func() {
			if len(buf) >= 4 {
				if s := string(utf16.Decode(buf)); s != "" {
					out = append(out, s)
				}
			}
			buf = buf[:0]
		}
		for i := parity; i+1 < len(data); i += 2 {
			c := uint16(data[i]) | uint16(data[i+1])<<8
			if isPrintableWide(c) {
				buf = append(buf, c)
			} else {
				flush()
			}
		}
		flush()
	}
	return out
}

// ansiStrings 从字节流里扫出 ASCII/ANSI 字符串。
func ansiStrings(data []byte) []string {
	var out []string
	var buf []byte
	flush := func() {
		if len(buf) >= 6 {
			out = append(out, string(buf))
		}
		buf = buf[:0]
	}
	for _, c := range data {
		if c >= 0x20 && c < 0x7F {
			buf = append(buf, c)
		} else {
			flush()
		}
	}
	flush()
	return out
}

func isPrintableWide(c uint16) bool {
	return (c >= 0x20 && c < 0x7F) || (c >= 0x4E00 && c <= 0x9FFF) || c == 0x3000
}

// looksLikeExePath 判断字符串是否像指向 exe 的路径。
func looksLikeExePath(s string) bool {
	t := strings.TrimSpace(s)
	if len(t) < 5 {
		return false
	}
	low := strings.ToLower(t)
	if !strings.HasSuffix(low, ".exe") {
		return false
	}
	// 必须含路径分隔符或盘符，排除 "foo.exe" 这类碎片
	if !strings.ContainsAny(t, `\/`) && !strings.Contains(t, ":") {
		return false
	}
	// 排除明显的非目标字符串
	if strings.Contains(low, "shell32.dll") || strings.Contains(low, ".dll,") {
		return false
	}
	return true
}

// expandEnv 展开 %VAR% 与 ~ 等环境变量。
func expandEnv(p string) string {
	p = strings.TrimSpace(p)
	p = strings.Trim(p, "\x00")
	// %windir%\explorer.exe 这类：Go 的 os.Expand 只认 $VAR / ${VAR}，
	// 所以先把 %VAR% 手工替换掉。
	if strings.Contains(p, "%") {
		var b strings.Builder
		for i := 0; i < len(p); i++ {
			if p[i] != '%' {
				b.WriteByte(p[i])
				continue
			}
			j := strings.IndexByte(p[i+1:], '%')
			if j < 0 {
				b.WriteByte(p[i])
				continue
			}
			name := p[i+1 : i+1+j]
			if v, ok := os.LookupEnv(name); ok && v != "" {
				b.WriteString(v)
			} else {
				b.WriteString("%" + name + "%")
			}
			i += j + 1
		}
		p = b.String()
	}
	return p
}

// u32 读取小端 uint32。
func u32(b []byte, off int) uint32 {
	if off+4 > len(b) {
		return 0
	}
	return uint32(b[off]) | uint32(b[off+1])<<8 | uint32(b[off+2])<<16 | uint32(b[off+3])<<24
}

// ============================================================
// 路径类型与解析入口
// ============================================================

// PathKind 拖入/选择的路径类型。
type PathKind string

const (
	KindExe     PathKind = "exe"
	KindLnk     PathKind = "lnk"
	KindURL     PathKind = "url"
	KindDir     PathKind = "dir"
	KindUnknown PathKind = "unknown"
)

// ResolveResult 解析结果。
type ResolveResult struct {
	Kind       PathKind       `json:"kind"`
	Input      string         `json:"input"`
	Exe        string         `json:"exe"`
	AltExes    []string       `json:"alt_exes,omitempty"`
	WatchDir   string         `json:"watch_dir,omitempty"`
	Steam      *SteamGame     `json:"steam"`
	Candidates []ExeCandidate `json:"candidates"`
	Suggested  string         `json:"suggested"`
	BlogName   string         `json:"blog_name,omitempty"`
	Message    string         `json:"message"`
	Error      string         `json:"error"`
}

// ClassifyPath 判断路径类型。
func ClassifyPath(p string) PathKind {
	st, err := os.Stat(p)
	if err != nil {
		return KindUnknown
	}
	if st.IsDir() {
		return KindDir
	}
	switch strings.ToLower(filepath.Ext(p)) {
	case ".exe":
		return KindExe
	case ".lnk":
		return KindLnk
	case ".url":
		return KindURL
	}
	return KindUnknown
}

// ResolvePath 把用户拖入/选择的路径解析成可监控的程序。
func ResolvePath(p string) ResolveResult {
	p = strings.TrimSpace(strings.Trim(p, `"`))
	res := ResolveResult{Input: p}

	if p == "" {
		res.Error = "路径为空"
		return res
	}

	kind := ClassifyPath(p)
	res.Kind = kind

	switch kind {
	case KindDir:
		cands := ScanDirExeCandidates(p, 20)
		if len(cands) == 0 {
			res.Error = "该文件夹内没有找到可执行程序 (.exe)。"
			return res
		}
		res.Candidates = cands
		res.Exe = cands[0].Path
		res.WatchDir = p
		folderName := filepath.Base(p)
		res.BlogName = folderName
		res.Suggested = suggestOLEDName(folderName, cands[0].Name)
		res.Message = fmt.Sprintf("已扫描文件夹「%s」，自动定位游戏主程序并开启全目录进程追踪。", folderName)
		return res

	case KindUnknown:
		res.Error = "无法识别这个文件。支持 .exe、.lnk（快捷方式）、.url（Steam 快捷方式）或直接拖入游戏文件夹。"
		return res

	case KindExe:
		return enrichResolvedExe(p, "", &res)

	case KindLnk:
		target, err := resolveLnk(p)
		if err != nil || target == "" {
			res.Error = fmt.Sprintf("解析快捷方式失败：%v。可以改用「浏览文件…」直接选 exe 或拖入游戏文件夹。", err)
			return res
		}
		if strings.EqualFold(filepath.Ext(target), ".url") {
			return resolveSteamShortcut(p, target, &res)
		}
		if strings.EqualFold(filepath.Ext(target), ".lnk") {
			if t2, e2 := resolveLnk(target); e2 == nil && t2 != "" {
				target = t2
			}
		}
		if !strings.EqualFold(filepath.Ext(target), ".exe") {
			res.Error = fmt.Sprintf("快捷方式指向的不是 exe：%s", target)
			return res
		}
		shortcutTitle := cleanShortcutDisplayTitle(
			strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)),
			target,
		)
		return enrichResolvedExe(target, shortcutTitle, &res)

	case KindURL:
		return resolveSteamShortcut(p, p, &res)
	}

	return res
}

// resolveSteamShortcut 处理 .url（Steam 游戏快捷方式）。
func resolveSteamShortcut(origPath, urlPath string, res *ResolveResult) ResolveResult {
	res.Input = origPath
	data, err := os.ReadFile(urlPath)
	if err != nil {
		res.Error = "读取 .url 文件失败：" + err.Error()
		return *res
	}
	appid := ParseSteamURL(string(data))
	if appid == "" {
		res.Error = "这个 .url 不是 Steam 游戏快捷方式（里面没有 steam://rungameid/）。"
		return *res
	}

	game := LookupSteamApp(appid)
	res.Steam = game
	if game.Name != "" {
		res.BlogName = game.Name
		res.Suggested = sanitizeDisplay(game.Name)
	}

	if !game.Installed {
		res.Message = fmt.Sprintf("识别到 Steam 游戏「%s」(appid %s)，但没找到已安装的目录，请手动选择 exe。",
			fallbackStr(game.Name, "未知"), appid)
		return *res
	}

	res.WatchDir = game.FullPath
	res.Candidates = ListExeCandidates(game, 20)
	switch {
	case len(res.Candidates) == 0:
		res.Message = fmt.Sprintf("识别到「%s」，但安装目录里没找到 exe，请手动选择。", game.Name)
	case len(res.Candidates) == 1:
		res.Exe = res.Candidates[0].Path
		res.Message = fmt.Sprintf("识别到「%s」，目录里只有一个 exe，已自动选中并绑定游戏目录。", game.Name)
	default:
		if res.Candidates[0].Preferred {
			res.Exe = res.Candidates[0].Path
		}
		if RunningAppID() == appid {
			res.Message = fmt.Sprintf("识别到「%s」，Steam 显示它正在运行，已预选主程序（可切换）。", game.Name)
		} else {
			res.Message = fmt.Sprintf("识别到「%s」，已从 %d 个候选中自动预选主程序并开启目录追踪。",
				game.Name, len(res.Candidates))
		}
	}
	return *res
}

func enrichResolvedExe(exePath, hintTitle string, res *ResolveResult) ResolveResult {
	res.Exe = exePath
	watchDir := inferStandaloneGameRoot(exePath)
	res.WatchDir = watchDir

	baseTitle := strings.TrimSpace(hintTitle)
	if baseTitle == "" {
		baseTitle = friendlyNameForExe(exePath, filepath.Base(exePath), nil)
	}
	res.BlogName = baseTitle
	res.Suggested = suggestOLEDName(baseTitle, filepath.Base(exePath))

	// 若选中的 exe 是启动器/引导壳，或所在游戏专属目录内有子目录真实主程序（如 Unreal Shipping / HoYoPlay games\*），自动扫描全部候选！
	scanRoot := watchDir
	if scanRoot == "" {
		// 即便顶层是共享启动器目录（如 HoYoPlay），若选中的本身是启动器，也向下扫出其管理的真实游戏供直接选择
		if isLikelyLauncherExe(exePath, 0) {
			dir := filepath.Dir(exePath)
			if !isBroadSystemOrCollectionDir(dir) {
				scanRoot = dir
			}
		}
	}

	if scanRoot != "" {
		cands := ScanDirExeCandidates(scanRoot, 20)
		if len(cands) > 1 {
			res.Candidates = cands
			if isLikelyLauncherExe(exePath, 0) && len(cands) > 0 && cands[0].Preferred && normPath(cands[0].Path) != normPath(exePath) {
				// 自动切到真实游戏主程序，同时把原启动器记入 AltExes！
				res.AltExes = []string{exePath}
				res.Exe = cands[0].Path
				// 重新为真实游戏主程序推导更精准的专属目录（例如从 HoYoPlay\launcher.exe 收敛到 HoYoPlay\games\Star Rail Games）
				if subWatch := inferStandaloneGameRoot(res.Exe); subWatch != "" {
					res.WatchDir = subWatch
				}
				if hintTitle == "" || strings.Contains(strings.ToLower(hintTitle), "launcher") || strings.Contains(hintTitle, "启动器") {
					res.BlogName = friendlyNameForExe(res.Exe, filepath.Base(res.Exe), nil)
					res.Suggested = suggestOLEDName(res.BlogName, filepath.Base(res.Exe))
				}
				res.Message = fmt.Sprintf("检测到「%s」是启动器/引导程序，已自动定位真实游戏本体「%s」并开启目录级追踪（不通过启动器运行也能准确记录）。",
					filepath.Base(exePath), filepath.Base(res.Exe))
				return *res
			}
		}
	}

	if res.WatchDir != "" {
		res.Message = "已解析程序并绑定游戏目录（同目录下子进程或非启动器直启均可自动识别）"
	} else {
		res.Message = "已解析可执行文件"
	}
	return *res
}

// cleanShortcutDisplayTitle 剥离 Windows 快捷方式默认生成的「.exe - 快捷方式 / - Shortcut」后缀；
// 若剥离后仅仅等于裸 exe 文件名（如 LOOPERS PLUS_chs），优先回退到游戏专属文件夹名（如 LOOPERS PLUS）。
func cleanShortcutDisplayTitle(rawTitle, targetExe string) string {
	s := stripWindowsShortcutNoise(rawTitle)
	if s == "" {
		return ""
	}
	if targetExe != "" {
		exeStem := strings.TrimSuffix(filepath.Base(targetExe), filepath.Ext(targetExe))
		if strings.EqualFold(s, exeStem) {
			if root := inferStandaloneGameRoot(targetExe); root != "" {
				folder := strings.TrimSpace(filepath.Base(root))
				if folder != "" && !strings.EqualFold(folder, "bin") && !strings.EqualFold(folder, "game") {
					return folder
				}
			}
		}
	}
	return s
}

func stripWindowsShortcutNoise(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	for _, suf := range []string{
		" - 快捷方式",
		"- 快捷方式",
		" -快捷方式",
		"_快捷方式",
		" 的快捷方式",
		" - Shortcut",
		"- Shortcut",
	} {
		if len(s) > len(suf) && strings.EqualFold(s[len(s)-len(suf):], suf) {
			s = strings.TrimSpace(s[:len(s)-len(suf)])
			break
		}
	}
	for _, ext := range []string{".lnk", ".url", ".exe"} {
		if len(s) > len(ext) && strings.EqualFold(s[len(s)-len(ext):], ext) {
			s = strings.TrimSpace(s[:len(s)-len(ext)])
		}
	}
	return s
}

func fallbackStr(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
