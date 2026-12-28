<div align="center">

<img src="docs/logo.png" width="72" height="72" alt="OhMyTai" />

<h1>OhMyTai</h1>

<p>
  <strong>轻量、纯本地的 Windows 应用使用时长统计工具。</strong><br />
  平时安静待在托盘里，不联网、不记录窗口标题和网页地址；想按网站分开时，可以自己装上浏览器扩展（默认关，只记域名和网站图标）。关掉窗口就退出界面进程，把内存还给系统。中文、English 两种界面。
</p>

<p>
  <a href="https://github.com/everlastingQAQ/OhMyTai/releases/latest"><img src="https://img.shields.io/badge/Download-Windows%2010%20%2F%2011%20x64-387b92?style=flat-square" alt="Download for Windows 10/11 x64" /></a>
  <img src="https://img.shields.io/badge/Background%20RAM-~11%20MB-2f343d?style=flat-square" alt="Background RAM ~11 MB" />
  <img src="https://img.shields.io/badge/Local%20Only-Zero%20Network-2f7d5b?style=flat-square" alt="Local Only" />
  <img src="https://img.shields.io/badge/License-MIT-5e6068?style=flat-square" alt="MIT License" />
</p>

<p>
  <a href="#界面预览">界面预览</a> ·
  <a href="#下载与安装">下载与安装</a> ·
  <a href="#功能一览">功能一览</a> ·
  <a href="#隐私与数据">隐私与数据</a> ·
  <a href="#源码构建">源码构建</a>
</p>

</div>

<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/screenshots/overview-night.png" />
  <source media="(prefers-color-scheme: light)" srcset="docs/screenshots/overview-day.png" />
  <img src="docs/screenshots/overview-day.png" alt="OhMyTai 概览视图" width="96%" />
</picture>

<sub>随清晨、白天、傍晚与夜里自动变换天色，也可在设置里固定白天、傍晚或夜里，并自定义配色（预览里的应用、网站和时长都是虚构的）。</sub>

</div>

| 后台常驻内存 | 界面进程 | 联网行为 | 隐私记录 |
| :---: | :---: | :---: | :---: |
| **`约 11 MB`** | **关窗即退出** | **纯本地零联网** | **默认只记应用时长** |

---

## 界面预览

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/overview-day.png" alt="傍晚的今日概览、网站和时间轴" />
      <br /><sub><b>今日概览与时间轴</b> · 每小时主要在用什么，和昨天比多了还是少了；浏览器可以展开看各个网站</sub>
    </td>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/overview-night.png" alt="夜间的周视图与半年方格" />
      <br /><sub><b>周 / 月 / 年与半年方格</b> · 夜间自动换成深色星空，一眼看清哪天、几点在用</sub>
    </td>
  </tr>
  <tr>
    <td colspan="2" align="center" valign="top">
      <img src="docs/screenshots/apps-categories.png" alt="应用与自定义分类管理" width="82%" />
      <br /><sub><b>应用与自定义分类</b> · 自由新建/改名/换色分类，不想统计的应用一键移入「不记录」</sub>
    </td>
  </tr>
</table>

---

## 下载与安装

适用于 **Windows 10（1809+）与 Windows 11（64 位）**，无需管理员权限：

1. 前往 [**GitHub Releases**](https://github.com/everlastingQAQ/OhMyTai/releases) 下载最新压缩包并解压。
2. 双击 `OhMyTai.exe`，程序会自动安放到用户目录并创建开始菜单快捷方式；后续升级直接双击新版即可，历史记录和设置自动保留。

> [!NOTE]
> - **SmartScreen 提示**：个人开源项目暂未购买商业代码签名证书，首次运行可能弹出“Windows 已保护你的电脑”。核对 Release 附带的 `SHA256SUMS` 后，点击 **更多信息 → 仍要运行** 即可。
> - **WebView2 运行时**：Windows 11 已内置；Windows 10 如未安装，首次启动会弹出引导页直达微软官方下载。

数据位置、彻底卸载方法与常见问题请见 [**用户与排障指南**](docs/USER_GUIDE.md)。

---

## 功能一览

| 功能 | 说明 |
| --- | --- |
| **多维度复盘** | 按日、周、月、年或自选日期看总时长、和上一段比、每小时时间轴与半年方格；在当天的图上拖一段可以放大细看。 |
| **按网站分开** | 装上浏览器扩展后（支持 Chrome、Edge，需在“设置 → 网站”里打开并手动安装），浏览器的时间按域名分开，带网站图标。 |
| **改正记录** | 时间轴上的一段时间可以删掉，或改记给别的应用，只改一部分也行；随时能撤销，原始记录不改。 |
| **建议分类** | 常见软件会给出建议分类，只在本机查表，确认后才改。 |
| **看视频、开会照常计时** | 常见浏览器和播放器在前台放视频（含静音）、腾讯会议和 Zoom 开会时，只要应用让屏幕保持常亮，不动键鼠也计时。名单见[用户指南](docs/USER_GUIDE.md#三计时规则应用识别与局限)。 |
| **托盘小面板** | 点一下托盘图标，看今天用了多久和用得最多的应用；可暂停 30 分钟、1 小时、到明天或一直暂停。 |
| **中英文界面** | 默认跟随 Windows 的显示语言，也可以在设置里固定中文或 English（浏览器扩展目前只有中文）。 |
| **自由分类与排除** | 默认记录用到的应用并跳过开始菜单、搜索框等系统浮层；分类可自建，同一软件的几个名字可以合并，或切为「只记选中的」。 |
| **备份与导出** | 备份、恢复，以及导出 CSV 表格，文件存在你选的位置。 |
| **天色外观** | 跟随天色、跟随系统，或固定白天 / 傍晚 / 夜里并自选主题色，窗口标题栏同步变色。 |
| **准确算时** | 锁屏、休眠与暂停即时停表；连续无操作满 5 分钟自动回扣为空闲。 |
| **轻量常驻** | 记录后台与界面窗口分开，关窗即退出界面进程。 |

---

## 隐私与数据

所有数据仅保存在当前用户的 `%LOCALAPPDATA%\OhMyTai\` 下，软件**不发起任何网络请求**。界面运行在系统的 Microsoft WebView2 运行时里，它自身的诊断与崩溃数据由 Windows 设置和微软隐私声明管理。

| 会保存在本机 | 绝不记录 |
| --- | --- |
| 应用使用时长记录（SQLite） | 窗口标题与文档名称 |
| 你的分类、排除规则与外观偏好 | 网页地址（URL）与浏览内容 |
| 应用图标缓存（排除即删）；打开网站扩展后的网站域名和网站图标 | 程序完整路径、键盘按键与屏幕画面 |

> 仅写入当前用户目录，不修改系统目录；完整文件清单与一键清理卸载步骤见 [用户与排障指南](docs/USER_GUIDE.md#八更新与彻底卸载)。

---

## 源码构建

<details>
<summary>展开查看本地构建步骤（需要 Go >= 1.26、Node.js >= 22.18、Python 3 与 Bash）</summary>

```bash
(cd backend && GOWORK=off CGO_ENABLED=0 go test -count=1 ./...)
(cd desktop && GOWORK=off CGO_ENABLED=0 go test -count=1 ./...)
(cd frontend && npm ci && npm run typecheck && npm test && npm run build)
OHMYTAI_TEST=1 bash desktop/build/build.sh repo "$PWD" HEAD /tmp/ohmytai-out
```

更多参数与离线复现构建说明见 [desktop/build/BUILD.md](desktop/build/BUILD.md)。

</details>

---

## 开源协议与致谢

- 本项目基于 [MIT License](LICENSE) 开源；第三方依赖与内嵌字体（SIL OFL 1.1）许可声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
- **致谢 / Inspiration**：产品灵感源于开源 Windows 使用时长统计工具 [Tai](https://github.com/Planshit/Tai)。
