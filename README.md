# OhMyTai

轻量、纯本地离线、隐私友好的 Windows 应用使用时长统计工具。

![白天概览视图](docs/screenshots/overview-day.png)

## 核心特性

- **100% 本地离线**：零遥测、零云同步、零联网请求（界面 CSP 严格锁定 `default-src 'none'`），所有统计数据仅保存在本机。
- **无常驻 WebView2，极低后台占用**：关闭主窗口即彻底结束界面进程；Windows 实测后台常驻仅约 **8.7 MB 内存 / 38 个 DLL**，并会在闲置时自动向系统归还空闲内存。图标提取由按需拉起的短命子进程完成（空闲 8 秒自动退出），常驻后台不加载外壳取图组件。
- **清晰直观的统计视图**：提供日、周、月、年概览，包含小时分布、时间轴、半年热力图、自定义分类与配色，以及随本地天色或系统深浅色自适应的外观。
- **开箱干净**：默认开启“用到的都记”（需首次明确同意后才建库与采集），自动跳过常见瞬态 Windows 系统壳浮层（如搜索框、开始菜单、托盘弹层等），也随时支持切换“只记选中的”或单键排除/恢复。

<table>
  <tr>
    <td><img src="docs/screenshots/overview-night.png" alt="夜间周视图与半年热力图" /></td>
    <td><img src="docs/screenshots/apps-categories.png" alt="应用与自定义分类管理" /></td>
  </tr>
</table>

> 以上预览图均使用仓库内纯合成示例数据渲染生成。

---

## 下载与安装

- **系统要求**：Windows 10（1809 及以上）或 Windows 11，64 位（x64），普通交互式用户登录（不支持以管理员权限运行或会话 0 启动）。
- **单 EXE 双击即用**：从 [Releases](../../releases) 下载最新发行包并解压，双击 `OhMyTai.exe`。程序会自动安置到 `%LOCALAPPDATA%\Programs\OhMyTai\OhMyTai.exe` 并创建开始菜单快捷方式，完成后原解压目录可直接删除。升级时直接双击新版 `OhMyTai.exe`，会自动通知旧版安全保存退出、替换程序并保留原有记录与自启设置。

### Windows SmartScreen 提示与 SHA-256 校验

OhMyTai 为个人开源项目，暂未购买商业代码签名证书。首次运行可能触发 Windows SmartScreen 的“Windows 已保护你的电脑”提示，属未签名开源软件的正常现象。确认文件校验无误后，点击 **“更多信息” → “仍要运行”** 即可。

建议在运行前核对发行页附带的 `SHA256SUMS`（所有 Release 产物均由 GitHub Actions 公开构建，且支持通过 `OhMyTai-src.zip` 逐字节复现）：

```powershell
# 在下载目录运行，比对输出与 SHA256SUMS 中的 OhMyTai.exe 哈希是否一致
Get-FileHash .\OhMyTai.exe -Algorithm SHA256
```

### WebView2 运行时要求

- **Windows 11**：系统默认内置 Microsoft Edge WebView2 运行时，开箱即用。
- **Windows 10**：若系统未安装 WebView2 运行时，首次运行会自动弹出原生状态窗口并引导一键打开微软官方下载页；在完成首次设置与同意前，后台不会开始任何采集。

---

## 隐私承诺与诚实边界

- **本地保存什么**：所有数据仅保存在当前用户的 `%LOCALAPPDATA%\OhMyTai\` 下，包括 SQLite 使用记录（`ohmytai.db`）、设置与分类（`settings.json`、`categories.json`、`look.json`）、匿名运行日志，以及独立私密目录 `icons\` 中允许记录应用的重编码 PNG 图标缓存。图标缓存以 **33 位纯哈希**命名（不含应用名或路径，单张 ≤ 20 KiB，设总数上限淘汰），在应用被排除或停止记录时会立即删除。
- **永不保存什么**：**绝不记录**程序完整路径、窗口标题、文档名、网址/URL、按键内容或屏幕画面。用于界面显示的活进程辅助名称（`Label`/`Hint`）仅在内存中按需读取，永不落盘。
- **诚实告知的已知边界**：
  - **首次同意门禁**：未完成首次确认前不创建数据库、不启动采集；开机自启默认关闭。
  - **浏览器无痕/隐私窗口**：仅按浏览器应用本身计入总时长，不会记录任何网站或页面明细；如不希望统计某浏览器，可将其设为“不记录”。
  - **空闲与视频播放规则**：连续无键鼠输入不足 5 分钟（300 秒）时暂计，达到 5 分钟时整段回扣为空闲。当前版本未配置媒体播放豁免来源，因此仅全屏/前台播放视频而超过 5 分钟无操作时同样会被回扣为空闲。
  - **权限与加密边界**：数据库为当前用户专属目录内的明文 SQLite 文件，程序要求目录权限限于当前用户与 SYSTEM，但不提供文件加密或同一账户内的进程隔离。

更详细的使用规则、数据文件清单、退出码与数据库恢复流程请参阅 [用户与排障指南](docs/USER_GUIDE.md)。

---

## 本机数据目录与彻底卸载

OhMyTai 只会在以下 4 个当前用户位置写入文件或注册表项，不写入系统目录，也不需要管理员权限：

| 位置 | 说明 |
| --- | --- |
| `%LOCALAPPDATA%\Programs\OhMyTai\` | 自安置后的程序本体 `OhMyTai.exe` |
| `%APPDATA%\Microsoft\Windows\Start Menu\Programs\OhMyTai.lnk` | 开始菜单快捷方式 |
| `HKCU\Software\Microsoft\Windows\CurrentVersion\Run` 下的 `OhMyTai` | 开机自启项（仅用户开启自启时存在） |
| `%LOCALAPPDATA%\OhMyTai\` | 使用记录、设置、图标缓存与日志目录 |

### 4 步彻底卸载

1. **关闭开机自启**：如曾开启自启，先在主窗口的 **设置** 中关闭“开机启动”。
2. **安全退出后台**：右键系统托盘中的 OhMyTai 图标，选择 **“退出 OhMyTai”** 并确认（等待进程完全退出；若托盘不可见，可在主窗口打开时再次双击程序打开状态窗口退出）。
3. **移除程序与快捷方式**：删除程序目录和开始菜单快捷方式（若上一步未在界面关闭自启，一并清理自启注册表项）。
4. **按需删除历史数据**：如确认不再保留使用记录，删除数据目录 `%LOCALAPPDATA%\OhMyTai\`。

也可以在确认已退出程序后，直接复制以下 PowerShell 命令执行清理：

```powershell
# 1. 移除开机自启项（如存在）
Remove-ItemProperty -Path 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'OhMyTai' -ErrorAction SilentlyContinue

# 2. 移除程序本体与开始菜单快捷方式
Remove-Item -Path "$env:LOCALAPPDATA\Programs\OhMyTai" -Recurse -Force -ErrorAction SilentlyContinue
Remove-Item -Path "$env:APPDATA\Microsoft\Windows\Start Menu\Programs\OhMyTai.lnk" -Force -ErrorAction SilentlyContinue

# 3. （可选）彻底删除所有本机历史记录、设置与缓存——不可恢复，请按需执行
# Remove-Item -Path "$env:LOCALAPPDATA\OhMyTai" -Recurse -Force -ErrorAction SilentlyContinue
```

---

## 从源码构建

需要 Go `>= 1.26`、Node.js `>= 22.18`、Python 3 与 Bash：

```bash
# 运行全部测试
(cd backend && GOWORK=off CGO_ENABLED=0 go test -count=1 ./...)
(cd desktop && GOWORK=off CGO_ENABLED=0 go test -count=1 ./... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet -tags production ./...)
(cd frontend && npm ci && npm run typecheck && npm test && npm run build)

# 可复现交叉构建 Windows x64 OhMyTai.exe（同时产出源码 ZIP、清单与 SHA256SUMS）
OHMYTAI_TEST=1 bash desktop/build/build.sh repo "$PWD" HEAD /tmp/ohmytai-out
```

完整构建参数、离线复现步骤与架构边界见 [desktop/build/BUILD.md](desktop/build/BUILD.md)；计时与采集细则见 [docs/time-rules.md](docs/time-rules.md) 和 [docs/windows-collector.md](docs/windows-collector.md)。

---

## 开源协议与致谢

- 本项目基于 [MIT License](LICENSE) 开源。
- 第三方 Go 模块与内嵌字体（SIL OFL 1.1）的完整版权与许可声明见 [THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md)。
- **致谢 / Inspiration**：OhMyTai 的产品灵感源于开源 Windows 使用时长统计工具 [Tai](https://github.com/Planshit/Tai)。OhMyTai 为独立从零设计的 Go + Wails 本地优先实现，不包含原版 Tai 的代码、数据库格式或美术素材。
