package appid

import "ohmytai/desktop/internal/lang"

// The names made up here for apps. Unlike other words they are kept: a name is
// written into the settings when its app is first recorded or picked, in the
// language of that moment, and stays.
var (
	notepad       = lang.T("记事本", "Notepad")
	wpsWriter     = lang.T("WPS 文字", "WPS Writer")
	wpsSheets     = lang.T("WPS 表格", "WPS Spreadsheets")
	wpsSlides     = lang.T("WPS 演示", "WPS Presentation")
	wechat        = lang.T("微信", "WeChat")
	feishu        = lang.T("飞书", "Feishu")
	dingtalk      = lang.T("钉钉", "DingTalk")
	netEaseMusic  = lang.T("网易云音乐", "NetEase Cloud Music")
	qqMusic       = lang.T("QQ 音乐", "QQ Music")
	tencentMeet   = lang.T("腾讯会议", "Tencent Meeting")
	tencentVideo  = lang.T("腾讯视频", "Tencent Video")
	fileExplorer  = lang.T("文件资源管理器", "File Explorer")
	systemSetting = lang.T("系统设置", "Settings")

	// unnamedApp is for an executable whose name has no letter to show.
	unnamedApp = lang.T("应用", "App")
	// storeApp is followed by a few letters of the identity.
	storeApp = lang.T("商店应用", "Store app")
)
