package appid

import (
	"strings"
	"unicode"
)

// Suggestions are local and exact. They never participate in identity,
// authorization, or exclusion matching.
type label struct{ name, category string }

var common = map[string]label{
	"code.exe": {"Visual Studio Code", "Work"}, "devenv.exe": {"Visual Studio", "Work"},
	"idea64.exe": {"IntelliJ IDEA", "Work"}, "pycharm64.exe": {"PyCharm", "Work"},
	"goland64.exe": {"GoLand", "Work"}, "webstorm64.exe": {"WebStorm", "Work"},
	"notepad.exe": {"记事本", "Work"}, "notepad++.exe": {"Notepad++", "Work"},
	"winword.exe": {"Word", "Work"}, "excel.exe": {"Excel", "Work"}, "powerpnt.exe": {"PowerPoint", "Work"},
	"wps.exe": {"WPS 文字", "Work"}, "et.exe": {"WPS 表格", "Work"}, "wpp.exe": {"WPS 演示", "Work"},
	"figma.exe": {"Figma", "Work"}, "photoshop.exe": {"Photoshop", "Work"},
	"windowsterminal.exe": {"Windows Terminal", "Work"}, "powershell.exe": {"Windows PowerShell", "Work"},
	"obsidian.exe": {"Obsidian", "Study"}, "anki.exe": {"Anki", "Study"}, "zotero.exe": {"Zotero", "Study"},
	"onenote.exe": {"OneNote", "Study"}, "acrord32.exe": {"Acrobat Reader", "Study"},
	"wechat.exe": {"微信", "Communication"}, "weixin.exe": {"微信", "Communication"},
	"qq.exe": {"QQ", "Communication"}, "tim.exe": {"TIM", "Communication"},
	"slack.exe": {"Slack", "Communication"}, "feishu.exe": {"飞书", "Communication"},
	"telegram.exe": {"Telegram", "Communication"}, "discord.exe": {"Discord", "Communication"},
	"zoom.exe": {"Zoom", "Communication"}, "ms-teams.exe": {"Teams", "Communication"},
	"outlook.exe": {"Outlook", "Communication"}, "dingtalk.exe": {"钉钉", "Communication"},
	"steam.exe": {"Steam", "Entertainment"}, "epicgameslauncher.exe": {"Epic Games", "Entertainment"},
	"spotify.exe": {"Spotify", "Entertainment"}, "cloudmusic.exe": {"网易云音乐", "Entertainment"},
	"vlc.exe": {"VLC", "Entertainment"}, "qqmusic.exe": {"QQ 音乐", "Entertainment"},
	"chrome.exe": {"Google Chrome", "Uncategorized"}, "msedge.exe": {"Microsoft Edge", "Uncategorized"},
	"firefox.exe": {"Firefox", "Uncategorized"}, "explorer.exe": {"文件资源管理器", "Other"},
	"systemsettings.exe": {"系统设置", "Other"},
}

func Suggest(exe string) (name, category string) {
	if c, ok := common[Canonical(exe)]; ok {
		return c.name, c.category
	}
	if len(exe) >= 4 && strings.EqualFold(exe[len(exe)-4:], ".exe") {
		exe = exe[:len(exe)-4]
	}
	return Label(exe), "Uncategorized"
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
	return "应用"
}
