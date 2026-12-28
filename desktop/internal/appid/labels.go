package appid

import (
	"strings"
	"unicode"

	"ohmytai/desktop/internal/lang"
)

// Suggestions are local and exact. They never participate in identity,
// authorization, or exclusion matching.
type label struct {
	name     lang.Text
	category string
}

var common = map[string]label{
	"code.exe": {lang.T("Visual Studio Code", "Visual Studio Code"), "Work"}, "devenv.exe": {lang.T("Visual Studio", "Visual Studio"), "Work"},
	"idea64.exe": {lang.T("IntelliJ IDEA", "IntelliJ IDEA"), "Work"}, "pycharm64.exe": {lang.T("PyCharm", "PyCharm"), "Work"},
	"goland64.exe": {lang.T("GoLand", "GoLand"), "Work"}, "webstorm64.exe": {lang.T("WebStorm", "WebStorm"), "Work"},
	"notepad.exe": {notepad, "Work"}, "notepad++.exe": {lang.T("Notepad++", "Notepad++"), "Work"},
	"winword.exe": {lang.T("Word", "Word"), "Work"}, "excel.exe": {lang.T("Excel", "Excel"), "Work"}, "powerpnt.exe": {lang.T("PowerPoint", "PowerPoint"), "Work"},
	"wps.exe": {wpsWriter, "Work"}, "et.exe": {wpsSheets, "Work"}, "wpp.exe": {wpsSlides, "Work"},
	"figma.exe": {lang.T("Figma", "Figma"), "Work"}, "photoshop.exe": {lang.T("Photoshop", "Photoshop"), "Work"},
	"windowsterminal.exe": {lang.T("Windows Terminal", "Windows Terminal"), "Work"}, "powershell.exe": {lang.T("Windows PowerShell", "Windows PowerShell"), "Work"},
	"obsidian.exe": {lang.T("Obsidian", "Obsidian"), "Study"}, "anki.exe": {lang.T("Anki", "Anki"), "Study"}, "zotero.exe": {lang.T("Zotero", "Zotero"), "Study"},
	"onenote.exe": {lang.T("OneNote", "OneNote"), "Study"}, "acrord32.exe": {lang.T("Acrobat Reader", "Acrobat Reader"), "Study"},
	"wechat.exe": {wechat, "Communication"}, "weixin.exe": {wechat, "Communication"},
	"qq.exe": {lang.T("QQ", "QQ"), "Communication"}, "tim.exe": {lang.T("TIM", "TIM"), "Communication"},
	"slack.exe": {lang.T("Slack", "Slack"), "Communication"}, "feishu.exe": {feishu, "Communication"},
	"telegram.exe": {lang.T("Telegram", "Telegram"), "Communication"}, "discord.exe": {lang.T("Discord", "Discord"), "Communication"},
	"zoom.exe": {lang.T("Zoom", "Zoom"), "Communication"}, "ms-teams.exe": {lang.T("Teams", "Teams"), "Communication"},
	"outlook.exe": {lang.T("Outlook", "Outlook"), "Communication"}, "dingtalk.exe": {dingtalk, "Communication"},
	"steam.exe": {lang.T("Steam", "Steam"), "Entertainment"}, "epicgameslauncher.exe": {lang.T("Epic Games", "Epic Games"), "Entertainment"},
	"spotify.exe": {lang.T("Spotify", "Spotify"), "Entertainment"}, "cloudmusic.exe": {netEaseMusic, "Entertainment"},
	"vlc.exe": {lang.T("VLC", "VLC"), "Entertainment"}, "qqmusic.exe": {qqMusic, "Entertainment"},
	// Named only: which category they belong in is offered, not decided.
	"wemeetapp.exe": {tencentMeet, "Uncategorized"}, "qqlive.exe": {tencentVideo, "Uncategorized"},
	"potplayermini64.exe": {lang.T("PotPlayer", "PotPlayer"), "Uncategorized"}, "potplayermini.exe": {lang.T("PotPlayer", "PotPlayer"), "Uncategorized"},
	"potplayer64.exe": {lang.T("PotPlayer", "PotPlayer"), "Uncategorized"}, "potplayer.exe": {lang.T("PotPlayer", "PotPlayer"), "Uncategorized"},
	"chrome.exe": {lang.T("Google Chrome", "Google Chrome"), "Uncategorized"}, "msedge.exe": {lang.T("Microsoft Edge", "Microsoft Edge"), "Uncategorized"},
	"firefox.exe": {lang.T("Firefox", "Firefox"), "Uncategorized"}, "explorer.exe": {fileExplorer, "Other"},
	"systemsettings.exe": {systemSetting, "Other"},
}

// Suggest is the name and category a program starts out with, the name in l.
func Suggest(exe string, l lang.Lang) (name, category string) {
	if c, ok := common[Canonical(exe)]; ok {
		return c.name.In(l), c.category
	}
	if len(exe) >= 4 && strings.EqualFold(exe[len(exe)-4:], ".exe") {
		exe = exe[:len(exe)-4]
	}
	if name = Label(exe); name == unnamedApp.In(lang.ZH) {
		name = unnamedApp.In(l)
	}
	return name, "Uncategorized"
}

// Label is a short display suggestion, separate from the original EXE and
// the immutable identity. Reserve room for a disambiguating suffix.
func Label(text string) string {
	var b strings.Builder
	for _, r := range text {
		if b.Len() >= 68 {
			break
		}
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("_+-", r):
			b.WriteRune(r)
		default:
			b.WriteByte(' ')
		}
	}
	if n := strings.Join(strings.Fields(b.String()), " "); n != "" {
		return n
	}
	return unnamedApp.In(lang.ZH)
}
