package launch

import (
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/langfile"
	"ohmytai/desktop/internal/paths"
	"ohmytai/desktop/internal/winutil"
)

// What the program says before there is a background, or instead of one. It
// is all message boxes; their buttons are Windows' own.
var (
	usage          = lang.T("用法：OhMyTai.exe [--background]", "Usage: OhMyTai.exe [--background]")
	notElevated    = lang.T("请以普通权限运行 OhMyTai（不要“以管理员身份运行”）。", "Run OhMyTai normally, not as administrator.")
	strangerAnswer = lang.T("无法连接 OhMyTai 后台：连接对象不是本程序。", "Couldn't reach OhMyTai in the background: what answered isn't this program.")
	noAnswer       = lang.T("OhMyTai 后台没有响应，请稍后再试。", "OhMyTai isn't responding. Try again in a moment.")
	otherRunning   = lang.T("另一个版本的 OhMyTai 正在运行。请先从托盘退出它，再打开本版本。", "Another version of OhMyTai is running. Quit it from the tray, then open this one.")
	quitting       = lang.T("OhMyTai 正在退出，请稍后再启动。", "OhMyTai is quitting. Start it again in a moment.")
	askOlder       = lang.T("电脑上的 OhMyTai 比这个新。\n要换回这个旧版本吗？", "The OhMyTai on this computer is newer.\nGo back to this older version?")
	stillRunning   = lang.T("旧版本还没退出，没法换成新版。\n从托盘退出 OhMyTai，再打开一次这个新版。", "The old version is still running, so it couldn't be replaced.\nQuit OhMyTai from the tray, then open the new version again.")
)

// say words t in the language in force, read where the choice is kept.
func say(t lang.Text) string {
	system := winutil.UILanguage()
	kept := ""
	if layout, err := paths.Default(); err == nil {
		kept = layout.Language
	}
	return t.In(langfile.At(kept, system))
}

// ShowUsage says how the program is started, for arguments it does not know.
func ShowUsage() {
	winutil.MessageBox("OhMyTai", say(usage), winutil.MBOK|winutil.MBIconInfo)
}
