package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"syscall"
)

// ============================================================
// 打开文件夹 / 资源管理器
//
// 为什么不用 runtime.BrowserOpenURL("file:///..."):
//   该 API 是给 http(s) 用的，内部走 ShellExecute 的 URL 分支。
//   对 file:/// 目录它往往既不报错也不打开（被当作"URL 导航"处理），
//   实测在 WebView2 宿主里点「打开文件夹」毫无反应。
//
// 这里直接调 shell32!ShellExecuteW：
//   verb = "open", file = 文件夹绝对路径, 参数为空
// 系统会用默认关联（资源管理器）打开，这是最可靠的方式。
// ============================================================

// SW_SHOWNORMAL
const swShownormal = 1

// openPath 用系统默认方式打开文件或文件夹。
func openPath(path string) error {
	if path == "" {
		return fmt.Errorf("路径为空")
	}
	// 规范化：去掉尾部斜杠、转绝对路径（相对路径 ShellExecute 会按 exe 目录解析）
	abs, err := filepath.Abs(path)
	if err != nil {
		abs = path
	}
	// 目录必须存在，否则资源管理器会弹"找不到"且返回值也可能是成功
	if st, err := os.Stat(abs); err != nil {
		return fmt.Errorf("路径不存在：%s", abs)
	} else if !st.IsDir() {
		// 是文件就打开它的所在目录并选中它
		return revealInExplorer(abs)
	}

	// 直接用 explorer.exe 打开指定目录。
	//
	// 为什么不用 ShellExecuteW(verb="open")：
	// 实测它会让资源管理器"复用最近一个窗口"，实际打开的是别的位置
	// （例如程序自己所在的 build\bin），而不是传入的目录。
	// explorer.exe <绝对路径> 是确定性的：明确指定要打开哪个文件夹。
	return startExplorerAt(abs)
}

func resolveExplorerExe() string {
	windir := os.Getenv("WINDIR")
	if windir == "" {
		windir = os.Getenv("SystemRoot")
	}
	if windir == "" {
		windir = `C:\Windows`
	}
	candidates := []string{
		filepath.Join(windir, "explorer.exe"),
		filepath.Join(windir, "System32", "explorer.exe"),
		"explorer.exe",
	}
	for _, c := range candidates {
		if c == "explorer.exe" {
			return c
		}
		if _, err := os.Stat(c); err == nil {
			return c
		}
	}
	return "explorer.exe"
}

// startExplorerAt 用 explorer.exe 打开指定目录。
func startExplorerAt(dir string) error {
	exe := resolveExplorerExe()
	return spawnExplorerProcess(exe, `"`+exe+`" "`+dir+`"`)
}

// revealInExplorer 在资源管理器中选中指定文件（直接调 CreateProcess 启动 explorer.exe /select，不经过 cmd.exe /c，安全支持含 & % ^ 等特殊字符的目录名）。
func revealInExplorer(filePath string) error {
	abs, err := filepath.Abs(filePath)
	if err != nil {
		abs = filePath
	}
	exe := resolveExplorerExe()
	return spawnExplorerProcess(exe, `"`+exe+`" /select,"`+abs+`"`)
}

func spawnExplorerProcess(exe, cmdline string) error {
	exePtr, err := syscall.UTF16PtrFromString(exe)
	if err != nil {
		return err
	}
	argsPtr, err := syscall.UTF16PtrFromString(cmdline)
	if err != nil {
		return err
	}

	var si syscall.StartupInfo
	si.Flags |= syscall.STARTF_USESHOWWINDOW
	si.ShowWindow = swShownormal
	var pi syscall.ProcessInformation

	if err := syscall.CreateProcess(
		exePtr, argsPtr, nil, nil, false,
		0, nil, nil, &si, &pi,
	); err != nil {
		return fmt.Errorf("启动资源管理器失败: %w", err)
	}
	_, _ = syscall.WaitForSingleObject(pi.Process, 1200)
	_ = syscall.CloseHandle(pi.Thread)
	_ = syscall.CloseHandle(pi.Process)
	return nil
}

// logOpenResult 统一记录打开结果，便于排查。
func logOpenResult(what, path string, err error) {
	if err != nil {
		log.Printf("[open] %s 失败: %s -> %v", what, path, err)
		return
	}
	log.Printf("[open] %s 成功: %s", what, path)
}
