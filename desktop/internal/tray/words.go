package tray

import "ohmytai/desktop/internal/lang"

// Everything the icon, its menu and the native status window say.

// The state, as the tooltip and the status window give it.
var (
	labelRecording    = lang.T("正在记录", "Recording")
	labelPaused       = lang.T("已暂停", "Paused")
	labelConsent      = lang.T("尚未开始记录，需要先完成首次设置", "Not recording yet: finish setup first")
	labelStandby      = lang.T("另一个会话占用数据目录，本会话不记录", "Another session is using the data, so this one isn't recording")
	labelStarting     = lang.T("正在启动", "Starting")
	labelApplying     = lang.T("正在应用设置", "Applying settings")
	labelSourceRetry  = lang.T("采集暂时中断，正在重试", "Recording interrupted, retrying")
	labelSourceError  = lang.T("采集已停止，可重试", "Recording stopped. You can try again")
	labelCloseFailed  = lang.T("无法确认数据库已关闭，请退出后重新启动", "Couldn't confirm the database closed. Quit and start again")
	labelDataDir      = lang.T("无法安全访问数据文件，记录已停止。请检查路径、所有者和权限", "Can't safely access the data, so recording stopped. Check path and permissions")
	labelStorage      = lang.T("保存出错，记录已停止，可重试", "Saving failed, recording stopped. You can try again")
	labelRecovery     = lang.T("数据库需要恢复，记录已停止", "The database needs recovery. Recording stopped")
	labelConfig       = lang.T("设置有误，记录已停止", "Settings are invalid. Recording stopped")
	labelEndingReads  = lang.T("正在退出：结束读取", "Quitting: finishing reads")
	labelEndingSaving = lang.T("正在退出：保存最后的记录", "Quitting: saving the last records")
	labelReleasing    = lang.T("已停止记录，正在等待系统组件释放", "Recording stopped, waiting for system components")
	labelEndingFailed = lang.T("正在退出：保存失败，最后的记录可能没有保存", "Quitting: saving failed, the last records may be lost")
	labelStopping     = lang.T("正在退出", "Quitting")

	// These take what the status says of the end: a time, or a word or date.
	pausedUntilTime = lang.T("已暂停，%s 继续", "Paused until %s")
	pausedUntilDay  = lang.T("已暂停，%s继续", "Paused until %s")
)

// What the tooltip puts after the state.
var (
	tipToday     = lang.T(" · 今天 ", " · Today ")
	tipWrite     = lang.T(" · 保存有异常", " · Saving problem")
	tipIPC       = lang.T(" · 本机通信异常", " · Connection problem")
	tipRead      = lang.T(" · 读取卡住", " · Reading is stuck")
	tipSettings  = lang.T(" · 设置未保存", " · Settings not saved")
	tipAutostart = lang.T(" · 请检查登录启动项", " · Check the startup entry")
)

// The menu and the buttons of the status window.
var (
	doOpen     = lang.T("打开 OhMyTai", "Open OhMyTai")
	doStart    = lang.T("开始记录…", "Start recording…")
	doPause    = lang.T("暂停记录", "Pause recording")
	forHalf    = lang.T("30 分钟", "30 minutes")
	forHour    = lang.T("1 小时", "1 hour")
	forMorrow  = lang.T("到明天", "Until tomorrow")
	forGood    = lang.T("一直暂停", "Until I resume")
	doResume   = lang.T("继续记录", "Resume recording")
	doRetry    = lang.T("重试", "Try again")
	doStatus   = lang.T("状态…", "Status…")
	doQuit     = lang.T("退出 OhMyTai", "Quit OhMyTai")
	doKill     = lang.T("结束未响应的窗口", "Close stuck window")
	doDownload = lang.T("打开 WebView2 下载页", "Get WebView2")
	doMain     = lang.T("打开主窗口", "Open main window")
	doClose    = lang.T("关闭", "Close")
	doMinimize = lang.T("最小化", "Minimize")
)

// The body of the status window. A sentence that follows another on the same
// line begins with its own space in English.
var (
	statusNow        = lang.T("当前状态：", "Status: ")
	statusWVFailed   = lang.T("无法核验或初始化 WebView2。请检查运行时及应用数据目录的访问权限。", "WebView2 couldn't be checked or started. Check access to the runtime and to the app's data folder.")
	statusWVNoSetup  = lang.T("完成首次设置前不会记录。", " Nothing is recorded until setup is finished.")
	statusWVMissing  = lang.T("未检测到 Microsoft Edge WebView2 运行时，无法打开主窗口。", "Microsoft Edge WebView2 Runtime isn't installed, so the main window can't open.")
	statusWVNeeded   = lang.T("需安装 WebView2 才能完成首次设置，在此之前不会记录。", " Setup needs WebView2. Nothing is recorded until then.")
	statusStuck      = lang.T("现有窗口没有响应。", "The open window isn't responding.")
	statusCanClose   = lang.T("结束该窗口不会影响已保存的记录。", " Closing it doesn't affect saved records.")
	statusUnowned    = lang.T("尚未确认窗口归属，请等待重新连接。", " It isn't confirmed as ours yet. Wait for it to reconnect.")
	statusIPC        = lang.T("本机通信异常，请退出后重新启动。", "Connection problem. Quit and start again.")
	statusNoTray     = lang.T("托盘与重复启动入口暂不可用。关闭本窗口会将它最小化到任务栏。", "The tray icon and reopening don't work for now. Closing this window minimizes it to the taskbar.")
	statusUnsaved    = lang.T("设置尚未保存，稍后重试。", "Settings aren't saved yet. Will retry.")
	statusAutostart  = lang.T("请核对 Windows 登录启动项。", "Check the Windows startup entry.")
	statusVerifying  = lang.T("正在核验写入结果。", "Checking the result of a write.")
	statusFailed     = lang.T("写入失败，请保留数据文件。", "Writing failed. Keep the data files.")
	statusBufferFull = lang.T("待写缓冲区已满。", "The write buffer is full.")
	statusBufferNear = lang.T("待写缓冲区即将填满。", "The write buffer is almost full.")
	statusDiskFull   = lang.T("磁盘空间不足。", "Not enough disk space.")
	statusDelayed    = lang.T("保存已延迟至少 30 秒。", "Saving has been delayed for at least 30 seconds.")
	statusLost       = lang.T("本次运行已确认丢失 %d 秒。", "Confirmed lost in this run: %d sec.")
	statusPending    = lang.T("本次运行有 %d 秒尚未确认是否保存。", "Not yet confirmed saved in this run: %d sec.")
	statusReadStall  = lang.T("读取卡住，记录可能受影响。", "Reading is stuck. Recording may be affected.")
)

// The native window, its questions and what Windows shows at shutdown.
var (
	statusTitle = lang.T("OhMyTai 状态", "OhMyTai status")
	blockReason = lang.T("正在保存使用记录", "Saving your records")
	askKill     = lang.T("结束未响应的 OhMyTai 窗口？已保存的记录不受影响。", "Close the OhMyTai window that isn't responding? Saved records aren't affected.")
	askQuit     = lang.T("退出 OhMyTai？退出后不再记录，直到下次启动。", "Quit OhMyTai? Nothing is recorded until you start it again.")
	askFallback = lang.T("本机控制窗口暂时不可用。需要退出 OhMyTai 吗？选择“是”后还需确认。", "The control window isn't available. Quit OhMyTai? If you choose Yes, you'll be asked to confirm.")
	askOrPause  = lang.T("选择“否”可继续选择暂停记录。", " Choose No to pause recording instead.")
	askPause    = lang.T("暂停记录吗？之后可以从托盘或主窗口继续。", "Pause recording? You can resume from the tray or the main window.")
)
