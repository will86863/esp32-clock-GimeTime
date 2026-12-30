# GameTime v2.0.0 · 桌面使用时长统计与小屏/博客同步工具

Go + Wails v2 免安装单文件 Windows 桌面工具，采用 **Miuix + 液态玻璃**界面。既可将正在运行的游戏时长每秒通过局域网 UDP 推送至 ESP32 `0.96"` OLED 小屏，也可独立统计全机软件、Steam 游戏与网页视频每日使用时长，并可选对接开源个人博客 [**will-blog**](https://github.com/will86863/will-blog)。

<p align="center">
  <img src="../docs/img/gametime-overview.png" width="49%" alt="使用概览">
  <img src="../docs/img/gametime-stats.png" width="49%" alt="应用统计">
</p>
<p align="center">
  <img src="../docs/img/gametime-apps.png" width="49%" alt="软件选择与分类">
  <img src="../docs/img/gametime-settings.png" width="49%" alt="设置">
</p>

---

## 核心特性

- **ESP32 OLED 实时推送（无连接自愈 UDP）**：每秒发送 `{"running":true,"name":"Rewrite+","up":5124,"today":14520}` 至 `<esp32_ip>:5005`（固件侧约束 ASCII `≤16` 字符，界面自带实时校验；Wi-Fi 漫游或休眠唤醒自动重建 socket）。
- **Steam 库（含家庭共享）扫描与同引擎分辨**：支持拖入 `.exe` / `.lnk` / `.url`（自动清理 `- 快捷方式` 等后缀）或扫描已装软件与 Steam 库；按完整 `exe` 路径精准区分同引擎多款视觉小说。
- **软件、游戏与音视频会话统计**：
  - 游戏按进程存活完整对齐 Steam 计时；普通软件支持键鼠无操作挂机自动暂停计时；
  - 原生读取 Windows **SMTC 系统媒体会话**（网易云音乐、QQ 音乐、Spotify、本地播放器等）及配套 **Chrome / Edge MV3 浏览器扩展**（`browser-extension/`），精确采集网页视频进度与具体观看视频明细。
- **分类管理与隐私控制**：内置 9 大分类 + 自定义分类，支持默认黑名单或严格白名单上传策略，一键导出/导入分类规则 JSON。
- **开源博客联动（可选）**：支持向 `will-blog` 推送实时在线游戏（含按需去重上传客户端提取的高清图标）、音乐/视频封面与进度，以及 `HMAC-SHA256` 签名的每日屏幕时间加密同步。

---

## 配套浏览器视频扩展（可选）

1. 打开 Chrome 或 Edge 扩展页（`chrome://extensions` 或 `edge://extensions`），开启右上角「开发者模式」。
2. 点击「加载解压缩的扩展」，选择 [`browser-extension`](./browser-extension) 目录（或解压 Release 中的 `GameTime-BrowserExtension.zip`）。
3. 扩展仅与本机 `http://127.0.0.1:17580` 通信，零外网数据请求。

---

## 从源码编译

环境要求：**Go 1.22+**、**Node.js 20+**（运行时仅依赖 Windows 10 21H2+ / Windows 11 自带 WebView2）。

```bash
# 1. 构建前端静态资源（通过 //go:embed 嵌入单文件二进制）
cd frontend
npm install
npm run build
cd ..

# 2. 运行单元测试
go test ./...

# 3. 编译单文件免安装 GameTime.exe
go build -trimpath -ldflags "-s -w -H=windowsgui" -o build/bin/GameTime.exe .
```

本地配置与会话统计默认保存在 `%APPDATA%\GameTime\`。

## License

MIT
