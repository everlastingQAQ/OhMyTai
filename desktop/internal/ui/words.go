package ui

import "ohmytai/desktop/internal/lang"

// What the window process says itself: its file dialogs, the names they
// suggest and the message boxes for a window that cannot open. Everything
// inside the window is the page's.

// The dialogs.
var (
	pickApp       = lang.T("选择应用程序", "Choose an app")
	appFiles      = lang.T("应用程序 (*.exe)", "Apps (*.exe)")
	backupHolds   = lang.T("备份里有使用记录", "The backup holds your usage records")
	backupFiles   = lang.T("OhMyTai 备份", "OhMyTai backup")
	csvHolds      = lang.T("CSV 里有使用记录", "The CSV file holds your usage records")
	csvFiles      = lang.T("CSV 表格 (*.csv)", "CSV file (*.csv)")
	pickBackup    = lang.T("选择备份", "Choose a backup")
	backupStem    = lang.T("OhMyTai-备份-", "OhMyTai-backup-")
	intervalsStem = lang.T("OhMyTai-明细", "OhMyTai-sessions")
	dailyStem     = lang.T("OhMyTai-每日合计", "OhMyTai-daily-totals")
	// rangeTo stands between the two dates of an export's name.
	rangeTo = lang.T("至", "-to-")
)

// The message boxes of a window that cannot open.
var (
	otherBuild     = lang.T("正在运行的 OhMyTai 是另一个版本。请从托盘退出后重新打开。", "Another version of OhMyTai is running. Quit it from the tray, then open this one again.")
	noBackground   = lang.T("OhMyTai 后台未运行。请双击 OhMyTai 启动。", "OhMyTai isn't running. Double-click OhMyTai to start it.")
	probeFailed    = lang.T("无法核验 WebView2 运行时。请检查注册表和运行时文件的访问权限。", "Couldn't check the WebView2 Runtime. Check access to the registry and the runtime files.")
	webviewMissing = lang.T("未检测到 Microsoft Edge WebView2 运行时，无法打开窗口。可在托盘或状态窗口核对后台状态。\n\n是否打开微软的 WebView2 下载页？", "Microsoft Edge WebView2 Runtime isn't installed, so the window can't open. The tray and the status window show whether recording is on.\n\nOpen Microsoft's WebView2 download page?")
	profileUnsafe  = lang.T("无法安全访问 WebView2 数据目录，窗口未打开。请检查应用目录的所有者、权限和路径。", "Can't safely access the WebView2 data folder, so the window didn't open. Check the app folder's owner, permissions and path.")
	webviewFailed  = lang.T("无法初始化 WebView2，窗口不能打开。可在托盘或状态窗口核对后台状态。", "WebView2 couldn't start, so the window can't open. The tray and the status window show whether recording is on.")
)
