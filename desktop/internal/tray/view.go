// Package tray is the background's Win32 tray icon and the native status
// window used when the tray or WebView2 is unavailable (01-design §6.6).
// It talks to the supervisor only through View values and Callbacks; it
// imports neither the supervisor nor Wails.
package tray

import (
	"fmt"
	"time"
)

// View is what the tray shows.
type View struct {
	Phase                                 string
	Stop                                  string
	Code                                  string
	Paused                                bool
	Consent                               bool
	Unclean                               bool
	StatusRev                             uint64
	CaptureRev                            uint64
	UIDown, KeepStatus                    bool // do not launch a window on a missing pipe or lose the last exit path
	IPCFailed                             bool
	ReadStalled                           bool
	WriteBad                              bool // lost or unconfirmed seconds, or a write state to warn about
	SettingsBad                           bool // preference unsaved
	RecoveryNotice                        string
	WriteNear                             bool
	WriteState, WriteClass                string
	WriteFull, WriteDelayed, AutoMismatch bool
	Lost, Unconfirmed                     int
	UI                                    string // ui ownership: none, starting, ready, disconnected, adopting
	UIKillID                              uint64 // ticket for this process and disconnection
	UIStuck                               bool   // disconnected or adopting for more than 15 s
	WebView2OK, WebView2Failed            bool
}

// Callbacks run on goroutines started by the tray thread, except
// EndSession which the tray thread waits for (bounded by its budget).
type Callbacks struct {
	Show         func()
	Pause        func(baseRev uint64)
	Resume       func(baseRev uint64)
	Retry        func(statusRev uint64)
	Exit         func()
	KillUI       func(id uint64)
	OpenDownload func()
	ZoneCheck    func()
	Logf         func(string, ...any)
	TrayState    func(state string) // "ok", "retrying", "unavailable"
	// EndSession is WM_ENDSESSION(TRUE): start stopping and wait at most
	// the budget for the result.
	EndSession func(deadline time.Time)
}

// Control dispatch always uses the view that created the menu/button.
// A nested confirmation loop must not substitute a newer revision.
func (cb Callbacks) control(id int, v View) {
	switch id {
	case CmdOpen:
		if cb.Show != nil && v.Phase != "stopping" {
			cb.Show()
		}
	case CmdPause:
		if cb.Pause != nil && v.Phase == "recording" {
			cb.Pause(v.CaptureRev)
		}
	case CmdResume:
		if cb.Resume != nil && v.Phase == "paused" {
			cb.Resume(v.CaptureRev)
		}
	case CmdRetry:
		if cb.Retry != nil && retryable(v) {
			cb.Retry(v.StatusRev)
		}
	case CmdKill:
		if cb.KillUI != nil && v.UIStuck && v.UIKillID != 0 {
			cb.KillUI(v.UIKillID)
		}
	case CmdExit:
		if cb.Exit != nil && v.Phase != "stopping" {
			cb.Exit()
		}
	case CmdDownload:
		if cb.OpenDownload != nil {
			cb.OpenDownload()
		}
	}
}

// The message thread owns the deadline even if underlying shutdown work
// cannot run yet. The supervisor still finishes asynchronously if allowed.
func (cb Callbacks) shutdown(deadline time.Time) {
	if cb.EndSession == nil {
		return
	}
	done := make(chan struct{})
	go func() { defer close(done); cb.EndSession(deadline) }()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-done:
	case <-timer.C:
	}
}

// Backoff for icon registration, also used after Explorer restarts.
func retryDelay(attempt int) time.Duration {
	return min(time.Second<<min(attempt, 6), time.Minute)
}

// Label is the short state text used by the tooltip and the status window.
func Label(v View) string {
	switch v.Phase {
	case "recording":
		return "正在记录"
	case "paused":
		if v.Unclean {
			return "已暂停（上次未能确认正常结束，确认后可以继续记录）"
		}
		return "已暂停"
	case "consent_needed":
		return "尚未开始记录，需要先完成首次设置"
	case "standby":
		return "另一个会话占用数据目录，本会话不记录"
	case "starting", "opening":
		return "正在启动"
	case "reconfiguring":
		return "正在应用设置"
	case "source_retry":
		return "采集暂时中断，正在重试"
	case "source_error":
		return "采集已停止，可重试"
	case "storage_error":
		if v.Code == "close_failed" {
			return "无法确认数据库已关闭，请退出后重新启动"
		}
		if v.Code == "datadir" || v.Code == "lock" {
			return "无法安全访问数据文件，记录已停止。请检查路径、所有者和权限"
		}
		return "保存出错，记录已停止，可重试"
	case "recovery_needed":
		return "数据库需要恢复，记录已停止"
	case "config_error":
		return "设置有误，记录已停止"
	case "stopping":
		switch v.Stop {
		case "reads":
			return "正在退出：结束读取"
		case "saving":
			return "正在退出：保存最后的记录"
		case "releasing":
			return "已停止记录，正在等待系统组件释放"
		case "failed":
			return "正在退出：保存失败，最后的记录可能没有保存"
		}
		return "正在退出"
	}
	return v.Phase
}

// Tooltip is at most 127 UTF-16 units.
func Tooltip(v View) string {
	s := "OhMyTai · " + Label(v)
	if v.WriteBad {
		s += " · 保存有异常"
	}
	if v.IPCFailed {
		s += " · 本机通信异常"
	}
	if v.ReadStalled {
		s += " · 读取卡住"
	}
	if v.SettingsBad {
		s += " · 设置未保存"
	}
	if v.AutoMismatch {
		s += " · 请检查登录启动项"
	}
	r := []rune(s)
	if len(r) > 60 {
		r = append(r[:59], '…')
	}
	return string(r)
}

// Menu item identifiers.
const (
	CmdOpen = iota + 100
	CmdPause
	CmdResume
	CmdRetry
	CmdExit
	CmdStatus
	CmdKill
	CmdDownload
	CmdClose
)

// Item is one menu entry or status window button.
type Item struct {
	ID      int
	Text    string
	Enabled bool
}

// MenuItems is the tray menu for v. "开始记录…" only opens the consent page.
func MenuItems(v View) []Item {
	var out []Item
	open := "打开 OhMyTai"
	if v.Phase == "consent_needed" {
		open = "开始记录…"
	}
	out = append(out, Item{CmdOpen, open, v.Phase != "stopping"})
	switch v.Phase {
	case "recording":
		out = append(out, Item{CmdPause, "暂停记录", true})
	case "paused":
		out = append(out, Item{CmdResume, "继续记录", true})
	}
	if retryable(v) {
		out = append(out, Item{CmdRetry, "重试", true})
	}
	out = append(out, Item{CmdStatus, "状态…", true})
	out = append(out, Item{0, "", false})
	out = append(out, Item{CmdExit, "退出 OhMyTai", v.Phase != "stopping"})
	return out
}

func retryable(v View) bool {
	switch v.Phase {
	case "source_error", "recovery_needed", "config_error":
		return true
	case "storage_error":
		return v.Code != "close_failed"
	}
	return false
}

// StatusButtons are the native status window's controls. Exit appears only
// when the tray is unavailable (the page never offers exit).
func StatusButtons(v View, trayOK bool) []Item {
	var out []Item
	switch v.Phase {
	case "recording":
		out = append(out, Item{CmdPause, "暂停记录", true})
	case "paused":
		out = append(out, Item{CmdResume, "继续记录", true})
	}
	if retryable(v) {
		out = append(out, Item{CmdRetry, "重试", true})
	}
	if v.UIStuck && v.UIKillID != 0 {
		out = append(out, Item{CmdKill, "结束未响应的窗口", true})
	}
	if !v.WebView2OK && !v.WebView2Failed {
		out = append(out, Item{CmdDownload, "打开 WebView2 下载页", true})
	}
	if !trayOK {
		if !v.UIDown && (v.WebView2OK || v.WebView2Failed) && !v.UIStuck && v.Phase != "stopping" {
			out = append(out, Item{CmdOpen, "打开主窗口", true})
		}
		out = append(out, Item{CmdExit, "退出 OhMyTai", v.Phase != "stopping"})
	}
	label := "关闭"
	if v.KeepStatus {
		label = "最小化"
	}
	out = append(out, Item{CmdClose, label, true})
	return out
}

// StatusText is the body of the native status window.
func StatusText(v View) string {
	s := "当前状态：" + Label(v)
	if v.WebView2Failed {
		s += "\r\n\r\n无法核验或初始化 WebView2。请检查运行时及应用数据目录的访问权限。"
		if v.Phase == "consent_needed" {
			s += "完成首次设置前不会记录。"
		}
	} else if !v.WebView2OK {
		s += "\r\n\r\n未检测到 Microsoft Edge WebView2 运行时，无法打开主窗口。"
		if v.Phase == "consent_needed" {
			s += "需安装 WebView2 才能完成首次设置，在此之前不会记录。"
		}
	}
	if v.UIStuck {
		s += "\r\n\r\n现有窗口没有响应。"
		if v.UIKillID != 0 {
			s += "结束该窗口不会影响已保存的记录。"
		} else {
			s += "尚未确认窗口归属，请等待重新连接。"
		}
	}
	if v.IPCFailed {
		s += "\r\n本机通信异常，请退出后重新启动。"
	}
	if v.KeepStatus {
		s += "\r\n托盘与重复启动入口暂不可用。关闭本窗口会将它最小化到任务栏。"
	}
	if v.SettingsBad {
		s += "\r\n设置尚未保存，稍后重试。"
	}
	if v.AutoMismatch {
		s += "\r\n请核对 Windows 登录启动项。"
	}
	if v.RecoveryNotice != "" {
		s += "\r\n" + v.RecoveryNotice
	}
	if v.WriteState == "verifying" {
		s += "\r\n正在核验写入结果。"
	}
	if v.WriteState == "failed" {
		s += "\r\n写入失败，请保留数据文件。"
	}
	if v.WriteFull {
		s += "\r\n待写缓冲区已满。"
	} else if v.WriteNear {
		s += "\r\n待写缓冲区即将填满。"
	}
	if v.WriteClass == "full" {
		s += "\r\n磁盘空间不足。"
	}
	if v.WriteDelayed {
		s += "\r\n保存已延迟至少 30 秒。"
	}
	if v.Lost > 0 {
		s += fmt.Sprintf("\r\n本次运行已确认丢失 %d 秒。", v.Lost)
	}
	if v.Unconfirmed > 0 {
		s += fmt.Sprintf("\r\n本次运行有 %d 秒尚未确认是否保存。", v.Unconfirmed)
	}
	if v.ReadStalled {
		s += "\r\n\r\n读取卡住，记录可能受影响。"
	}
	return s
}
