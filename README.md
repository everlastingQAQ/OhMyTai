<div align="center">

<img src="docs/logo.png" width="72" height="72" alt="OhMyTai" />

<h1>OhMyTai</h1>

<p>
  <strong>轻量、纯本地的 Windows 应用使用时长统计工具。</strong><br />
  平时安静待在托盘里，不联网、不记录窗口标题和网址；关掉窗口就退出界面进程，把内存还给系统。
</p>

<p>
  <a href="https://github.com/everlastingQAQ/OhMyTai/releases/latest"><img src="https://img.shields.io/badge/Download-Windows%2010%20%2F%2011%20x64-387b92?style=flat-square" alt="Download for Windows 10/11 x64" /></a>
  <img src="https://img.shields.io/badge/Background%20RAM-~8.7%20MB-2f343d?style=flat-square" alt="Background RAM ~8.7 MB" />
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

<sub>随清晨、白天、傍晚与夜里自动变换天色，也可在设置里固定主题或自定义配色（预览使用示例时长数据）。</sub>

</div>

| 后台常驻内存 | 界面进程 | 联网行为 | 隐私记录 |
| :---: | :---: | :---: | :---: |
| **`~8.7 MB`** | **关窗即退出** | **纯本地零联网** | **仅统计应用时长** |

---

## 界面预览

<table>
  <tr>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/overview-day.png" alt="白天概览与时间轴" />
      <br /><sub><b>今日概览与时间轴</b> · 柱状图看每小时主力应用，下方对比昨天同期</sub>
    </td>
    <td width="50%" align="center" valign="top">
      <img src="docs/screenshots/overview-night.png" alt="夜间周视图与半年热力图" />
      <br /><sub><b>周 / 月 / 年与半年热力图</b> · 夜间自动切入深色星空，一眼看清作息分布</sub>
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
| **多维度复盘** | 支持按日、周、月、年查看总时长、环比变化、每小时时间轴与近半年活动热力图。 |
| **极轻后台常驻** | 统计后台与界面窗口完全分离，关窗即释放界面进程；空闲后自动向系统归还多余内存。 |
| **自由分类与排除** | 默认自动记录用到的应用并跳过开始菜单、搜索框等系统浮层；支持新建/编辑分类，或切为「只记选中的」。 |
| **天色外观** | 支持跟随天色、跟随系统，或固定白天/夜里并自选主题色，窗口标题栏同步变色。 |
| **准确算时** | 锁屏、休眠与暂停即时停表；连续无操作满 5 分钟自动回扣为空闲，不虚增时长。 |

---

## 隐私与数据

所有数据仅保存在当前用户的 `%LOCALAPPDATA%\OhMyTai\` 下，软件**不发起任何网络请求**。

| 会保存在本机 | 绝不记录 |
| --- | --- |
| 应用使用时长记录（SQLite） | 窗口标题与文档名称 |
| 你的分类、排除规则与外观偏好 | 网页地址（URL）与浏览内容 |
| 允许记录的应用图标缓存（排除即删） | 程序完整路径、键盘按键与屏幕画面 |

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
- **致谢 / Inspiration**：产品灵感源于开源 Windows 使用时长统计工具 [Tai](https://github.com/Planshit/Tai)。OhMyTai 为独立从零实现的本地优先版本，不包含原版 Tai 的代码、数据库格式或美术素材。
