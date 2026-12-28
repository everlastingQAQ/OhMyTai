package bg

import (
	"strings"

	"ohmytai/desktop/internal/lang"
)

// What the background says in notifications, in the text of the tray and in
// its own message boxes. A balloon takes 255 characters, so the English is
// short.

// The notices about its own state.
var (
	recoveredNotice = lang.T("上次保存被打断，数据已自动修复，原文件另存了一份。", "A save was interrupted. The data is repaired and the original kept.")
	notRecording    = lang.T("现在没有在记录，请打开窗口处理。", "Not recording. Open the window to fix this.")
	overdueNotice   = lang.T("暂停时间到了，但设置没能保存，记录仍暂停。", "The pause is over, but it couldn't be saved. Still paused.")
	stillPaused     = lang.T("记录还暂停着。需要继续的话，点托盘图标。", "Recording is still paused. Click the tray icon to resume.")
	endlessNotice   = lang.T("结束时间没能存下，现在是一直暂停。", "The end time couldn't be saved, so the pause has no end.")
	unsavedPause    = lang.T("上次的设置没有保存成功，先暂停记录，确认后点“继续”。", "A change wasn't saved, so recording is paused. Check, then resume.")
	resetNotice     = lang.T("设置文件已损坏，已保留原件，需重新同意。", "Settings were damaged (original kept). Please agree again.")

	// lastTime comes before what the exit notice says of the run before.
	lastTime       = lang.T("上次", "Last time: ")
	goesOn         = lang.T("已自动继续记录。", "Recording resumed.")
	uncleanAndThen = lang.T("上次没有正常退出，", "OhMyTai didn't close properly last time.")
	uncleanOnly    = lang.T("上次没有正常退出。", "OhMyTai didn't close properly last time.")
)

// How a run ended, or did not.
var (
	exitUnfinished = lang.T("退出没有做完。", "Quitting didn't finish.")
	exitSource     = lang.T("运行时记录中断过，可能少记了一会儿。", "Recording broke off; some time may be missing.")
	exitClose      = lang.T("没能确认数据库已经关好。数据文件请先留着别动。", "The database may not have closed. Keep the data files.")
	exitWrite      = lang.T("运行时写入出错。数据文件请先留着别动。", "Writing failed. Keep the data files.")
	exitLost       = lang.T("已确认丢失 %d 秒。", "%d sec lost.")
	exitUnknown    = lang.T("有 %d 秒尚未确认是否保存。", "%d sec may not be saved.")
)

// What a command from the tray, or a broken link, comes to.
var (
	recordingMoved = lang.T("记录状态已变化，请核对后重新操作。", "Recording changed meanwhile. Check and try again.")
	stateMoved     = lang.T("状态已变化，请核对后重新操作。", "The state changed meanwhile. Check and try again.")
	stayedPaused   = lang.T("无法保存设置，记录仍保持暂停。", "Couldn't save settings. Recording stays paused.")
	linkDown       = lang.T("本机通信中断。请从托盘或状态窗口退出后重新启动。", "Local connection lost. Quit from the tray or status window, then start again.")
	noDataDir      = lang.T("找不到本地应用数据目录，OhMyTai 无法启动。", "The local app data folder wasn't found, so OhMyTai can't start.")
)

// Durations, as the window writes them.
var (
	spentSeconds = lang.T("%d 秒", "%d sec")
	spentMinutes = lang.T("%d 分钟", "%d min")
	spentHours   = lang.T("%d 小时", "%d h")
	spentBoth    = lang.T("%d 小时 %d 分", "%d h %d min")
)

// sentences puts one after the other, as the language does.
func sentences(l lang.Lang, all ...string) string {
	var said []string
	for _, s := range all {
		if s != "" {
			said = append(said, strings.TrimSpace(s))
		}
	}
	if l == lang.EN {
		return strings.Join(said, " ")
	}
	return strings.Join(said, "")
}
