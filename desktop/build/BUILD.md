# OhMyTai 源码构建与可复现打包指南

## 单分支直接开发与测试

仓库根目录包含完整的 `backend/`、`frontend/`、`desktop/` 与 `docs/`，可直接克隆后本地运行测试与交叉构建：

```bash
# 后端单元测试
(cd backend && GOWORK=off CGO_ENABLED=0 go test -count=1 ./...)

# 桌面端单元测试 + Windows 生产构建 vet
(cd desktop && GOWORK=off CGO_ENABLED=0 go test -count=1 ./... && GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go vet -tags production ./...)

# 前端类型检查、单元测试与构建
(cd frontend && npm ci && npm run typecheck && npm test && npm run build)
```

桌面 Go 模块通过本地 `replace` 指向仓库内的 `../backend`。主要锁定依赖包括 Wails `v3.1.0`、winres `v0.3.1`、`golang.org/x/sys v0.49.0` 与纯 Go SQLite 驱动 `modernc.org/sqlite v1.64.0`（详见两个 Go 模块的 `go.mod` / `go.sum` 和前端 `package-lock.json`）。

## 环境要求

- **Go**：`>= 1.26.0`（需具备与仓库已生成设置页一致的 Unicode 数据；逐字节复现请使用与发行清单一致的工具链版本）
- **Node.js**：`>= 22.18` 及配套 `npm`
- **Python 3**（仅标准库）、**Bash**，以及常用 POSIX 工具（`tar`、`cmp`、`awk`、`find`、`sort`、`xargs`、`sha256sum`）

设置页使用宿主生成的 Unicode 小写映射和显示名字符范围，避免浏览器按整个单词转换大小写。构建脚本会在工作副本中运行 `desktop/tools/genapptext`，用 `cmp` 逐字节核对 `frontend/src/desktop/app-text.generated.ts`。若升级 Go 工具链导致 Unicode 表更新，请先在本地核验兼容性后再同步刷新该生成文件。

## 从 Git 仓库可复现打包（`repo` 模式）

`desktop/build/build.sh` 只读取仓库中指定提交（不修改工作区），先用 `git archive` 导出固定文件树、生成 `SOURCES.json` 与固定时间戳的确定性源码包 `OhMyTai-src.zip`，再在独立工作副本中完成前端构建、PE 资源生成、Windows x64 交叉编译、静态检查与 `SHA256SUMS` 生成：

```bash
OHMYTAI_TEST=1 bash desktop/build/build.sh repo "$PWD" HEAD /tmp/ohmytai-out
(cd /tmp/ohmytai-out && sha256sum -c SHA256SUMS)
```

- `OHMYTAI_TEST=1` 会同时在构建机上以 `CGO_ENABLED=0` 运行 `backend/` 和 `desktop/` 全量测试，并始终执行 Windows 生产标签 `go vet` 与前端全量单测。
- 输入与输出目录不要相互包含。脚本会在输出目录内创建中间工作目录 `work/`（`repo` 模式还会创建 `src/`）与构建日志，**这些中间文件包含构建机路径，不随发行包分发**；对外分发仅上传 `SHA256SUMS` 中列出的最终交付文件。

## 无 Git 从源码包重建（`src` 模式）

在包含发布产物与 `OhMyTai-src.zip` 的目录中执行：

```bash
sha256sum -c SHA256SUMS
mkdir unpacked
python3 -I -m zipfile -e OhMyTai-src.zip unpacked
src="$PWD/unpacked/OhMyTai-src"
python3 -I "$src/desktop/build/manifest.py" verify "$src"
OHMYTAI_TEST=1 bash "$src/desktop/build/build.sh" src "$src" "$PWD/rebuild"
(cd rebuild && sha256sum -c SHA256SUMS)
cmp OhMyTai.exe rebuild/OhMyTai.exe
```

离线环境重建时，提前预热 `$GOMODCACHE/cache/download` 与 `$npm_config_cache/_cacache`，并设置：

```bash
export GOTOOLCHAIN=local GOWORK=off GOENV=off GOTELEMETRY=off
export GOPROXY=off GOSUMDB=off npm_config_offline=true
export npm_config_update_notifier=false npm_config_userconfig=/dev/null
export GOMODCACHE npm_config_cache
```

## 构建参数与架构边界说明

- **编译目标**：`GOOS=windows GOARCH=amd64 CGO_ENABLED=0`，固定参数 `-trimpath -buildvcs=false -tags production` 与 `-ldflags "-H windowsgui -s -w -X ohmytai/desktop/internal/launch.Build=<build_id>"`。
- **浏览器辅助程序**：`cmd/browserhost` 先编译到 `desktop/internal/browsersetup/payload/browserhost.exe`（同样的固定参数，不带 `-X`，也不带 `-H windowsgui`），再嵌进 `OhMyTai.exe`。它特意编成控制台程序：浏览器经 `cmd.exe` 启动它，而 `cmd.exe` 只有对控制台程序才肯定等它结束，后台要顺着 `cmd.exe` 往上找到浏览器；控制台由浏览器以隐藏方式建好，不会出现窗口。构建时用 `pecheck.py` 核对它的子系统（`pecheck-browserhost.json`）。打开“网站”时由程序写到数据目录。它的 SHA-256 记在 `build-manifest.json`。没有这一步编出的 `OhMyTai.exe` 打开开关会提示没弄好。
- **静态边界校验**：
  - `pecheck.py --expect` 校验 PE32+、`WINDOWS_GUI` 子系统、仅静态导入 `kernel32.dll`、清单 `asInvoker` / `PerMonitorV2` / Common Controls 6 / Windows 10+ 支持及图标/版本资源。
  - 构建脚本同时校验 `internal/ui` 不链接数据库与后台包、`internal/bg` 不链接 Wails，以及 `desktop` 选中的后端模块版本与 `backend/go.mod` 完全一致。
- **文件版本号**：`<major>.<minor>.<2026-01-01 UTC 起的天数>.<当天的分钟>`，取自 `SOURCES.json` 中的 `commitTime`（通过 `-time` 传给 `mkres`），确保从源码包重建得到逐字节一致的 `OhMyTai.exe`。
- **内存回收与 `go:linkname`**：`desktop/internal/rest` 通过 `//go:linkname` 绑定 `modernc.org/libc@v1.80.1` 的内部分配器与互斥锁以按需归还空闲内存。由于 Go 不在编译期检查 `//go:linkname` 符号名，升级 `modernc.org/libc` 或 `modernc.org/memory` 后**必须在 Linux 和 Windows 两个平台原生运行 `go test -count=1 ./internal/rest`**。
- **Windows 原生测试**：交叉构建与 `pecheck.py` 无法代替真 Windows 环境下的权限、注册表、WebView2、消息泵与托盘验证。在 Windows 上可直接运行：

```bash
(cd desktop && GOWORK=off CGO_ENABLED=0 go test -count=1 ./internal/rest ./internal/winutil ./internal/paths ./internal/webview2 ./internal/launch)
(cd backend && GOWORK=off CGO_ENABLED=0 go test -count=1 ./collector/internal/desktop)
```

- **说明**：部分较新 Go 版本在执行 `go mod verify` 时会对本地 `replace` 的 `ohmytai/backend v0.0.0` 报 `missing ziphash`（本地目录无远程模块压缩包），属预期行为；校验 `go.sum` 时可独立核对本地目录树与其余远程依赖哈希。
