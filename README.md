# ESP32 双屏桌面天气时钟 & GameTime v2.0.0 使用统计上位机

一块 **ESP32** 驱动的桌面双屏摆件（1.54" TFT 天气时钟 + 0.96" OLED 实时游戏计时）与 **Windows 液态玻璃桌面使用统计软件 `GameTime v2.0.0`**。
**两部分既可组合联动，也可完全独立使用** —— 只刷固件就是纯桌面天气时钟，只装 `GameTime.exe` 就是免安装单文件电脑游戏/软件/网页视频时长统计工具。

<p align="center">
  <img src="docs/img/device.jpg" width="600" alt="ESP32 天气时钟 + 游戏时长 OLED 实拍">
</p>

<p align="center">
  <a href="https://github.com/will86863/esp32-clock-GimeTime/releases"><img src="https://img.shields.io/github/v/release/will86863/esp32-clock-GimeTime?style=flat-square" alt="Release"></a>
  <img src="https://img.shields.io/badge/GameTime-v2.0.0-3482ff?style=flat-square" alt="GameTime v2.0.0">
  <img src="https://img.shields.io/badge/firmware-SDD%20V1.6.9-0ea5e9?style=flat-square" alt="Firmware">
  <img src="https://img.shields.io/badge/license-MIT-22c55e?style=flat-square" alt="License">
</p>

---

## 下载（Releases）

| 组件 | 下载文件 | 说明 |
| :--- | :--- | :--- |
| **GameTime 桌面端 (v2.0.0)** | [**GameTime.exe**](https://github.com/will86863/esp32-clock-GimeTime/releases/latest/download/GameTime.exe) | Windows 免安装单文件，双击即用（无需 ESP32 也可独立统计） |
| **浏览器视频扩展 (可选)** | [**GameTime-BrowserExtension.zip**](https://github.com/will86863/esp32-clock-GimeTime/releases/latest/download/GameTime-BrowserExtension.zip) | Chrome / Edge MV3 扩展，补充网页视频精确进度与后台标签识别 |
| **ESP32 固件（推荐升级）** | [**firmware-SDD-V1.6.9.bin**](https://github.com/will86863/esp32-clock-GimeTime/releases/latest/download/firmware-SDD-V1.6.9.bin) | 仅 app 分区（写 `0x10000`），保留已有 WiFi 配置与壁纸 |
| **ESP32 固件（全新整片）** | [**firmware-SDD-V1.6.9-merged-4MB.bin**](https://github.com/will86863/esp32-clock-GimeTime/releases/latest/download/firmware-SDD-V1.6.9-merged-4MB.bin) | 4MB 完整镜像（写 `0x0`），全新开发板首次刷入使用 |
| **Windows 一键烧录脚本** | [**flash.bat**](https://github.com/will86863/esp32-clock-GimeTime/releases/latest/download/flash.bat) | 与固件放同目录双击输入串口号即可免编译刷入 |

---

## 核心功能与界面预览

### 1. GameTime v2.0.0（Windows 桌面使用统计 & 小屏/博客同步）

<p align="center">
  <img src="docs/img/gametime-overview.png" width="49%" alt="GameTime v2.0.0 使用概览">
  <img src="docs/img/gametime-stats.png" width="49%" alt="GameTime v2.0.0 应用统计">
</p>
<p align="center">
  <img src="docs/img/gametime-apps.png" width="49%" alt="GameTime v2.0.0 软件选择与分类">
  <img src="docs/img/gametime-settings.png" width="49%" alt="GameTime v2.0.0 设置">
</p>

- **全新 Miuix + 液态玻璃界面**：支持浅色 / 深色 / AMOLED 纯黑、14 色 Monet 主题色、界面缩放与三种毛玻璃导航栏切换，常驻系统托盘。
- **ESP32 OLED 实时推送**：每秒通过局域网 `UDP 5005` 推送当前运行游戏名称与 `HH:MM:SS` 会话时长；无游戏运行时自动切换显示 `TODAY TOTAL` 今日合计（UDP 断网/切网卡自动重建自愈）。
- **Steam 库（含家庭共享）与同引擎精准分辨**：支持拖入 `.exe` / `.lnk` / `.url` 或一键扫描本机已安装软件与 Steam 库；按完整进程路径区分 `SiglusEngine.exe` / `RealLive.exe` 等同引擎多款 Galgame，游戏计时与 Steam 进程计时对齐。
- **全机软件与网页视频每日统计**：自动统计电脑软件、游戏及网页视频（Windows SMTC + Chrome/Edge 浏览器扩展双引擎）每日时长、24 小时分布与具体观看视频明细；键鼠挂机超时自动暂停普通软件计时（游戏与播放中视频不受影响）。
- **开源个人博客联动（可选）**：原生支持对接开源博客 [**will-blog**](https://github.com/will86863/will-blog)，向博客主页实时推送正在玩的游戏（含自动提取高清图标）、正在听的音乐与正在看的视频进度，并支持 `HMAC-SHA256` 加密同步每日电脑使用记录。

### 2. ESP32 桌面双屏天气时钟（`SmallDesktopDisplay V1.6.9`）

<p align="center">
  <img src="docs/img/web-console.jpg" width="400" alt="ESP32 网页控制台">
</p>

- **双屏独立显示**：1.54" TFT（240×240）展示 NTP 时钟、实时天气/空气质量、DHT30/SHT30 室内温湿度与最多 5 张自定义轮播壁纸；0.96" OLED（128×64）展示游戏时长。
- **全图形化网页控制台**：浏览器访问 `http://sd3.local` 或设备 IP，一键上传裁切壁纸、调背光时段亮度、自动取色与文字描边。
- **TTP223 触摸切图 & WiFi 断网退避自愈**：单击触摸切换壁纸；断网按 1→60 秒退避自动重连且不丢失已存密码。

---

## 硬件清单与接线表

完整立创 BOM 与嘉立创 EDA 转接板工程见 [`docs/hardware/`](docs/hardware/)（`BOM.xlsx`、`espclock_2026-10-21.epro2`）。

<p align="center">
  <img src="docs/hardware/pcb-preview.png" width="680" alt="PCB 原理图">
</p>

| 模块 | 引脚连接（ESP32-WROOM-32 经典 30 针，4MB Flash） | 说明 |
| :--- | :--- | :--- |
| **1.54" TFT (ST7789 SPI)** | `SCK`→**18**, `MOSI`→**23**, `CS`→**5**, `DC`→**27**, `RST`→**4**, `BL`→**33**, `VCC`→3.3V | 背光高电平点亮，PWM 调光 |
| **0.96" OLED (SSD1306)** | `SDA`→**21**, `SCL`→**22**, `VCC`→3.3V, `GND`→GND | I2C 地址 `0x3C` |
| **温湿度 (DHT30 / SHT30)** | `SDA`→**21**, `SCL`→**22**, `VCC`→3.3V, `GND`→GND | 与 OLED 并联共用 I2C（地址 `0x44`/`0x38`） |
| **触摸模块 (TTP223)** | `I/O`→**25**, `VCC`→3.3V, `GND`→GND | `A` 焊盘保持不焊 |
| **供电建议** | 外部 5V/1A → `VIN` | 若插 USB 反复重启属供电不足，请先接外部 5V 再烧录 |

---

## 从源码编译

- **GameTime (Windows, Go 1.22+ & Node.js 20+)**：详见 [`GameTime/README.md`](GameTime/README.md)
  ```bash
  cd GameTime/frontend && npm install && npm run build && cd ..
  go build -trimpath -ldflags "-s -w -H=windowsgui" -o build/bin/GameTime.exe .
  ```
- **ESP32 固件（Arduino Core 3.3.11，分区 `Huge APP 3MB No OTA/1MB SPIFFS`）**：
  ```bash
  arduino-cli compile --fqbn "esp32:esp32:esp32:PartitionScheme=huge_app" SmallDesktopDisplay
  ```

---

## 致谢 & License

- 固件原项目：**SmallDesktopDisplay**（by **Misaka** / **微车游**）
- 双屏联动固件改造与 **GameTime** 桌面程序：by **will86863**
- License：**MIT**
