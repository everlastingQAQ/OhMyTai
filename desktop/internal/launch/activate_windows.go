//go:build windows

package launch

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"ohmytai/desktop/internal/instance"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/winutil"
)

// Precheck refuses an elevated token and session 0 (01-design §2.1).
func Precheck() bool {
	if s, err := winutil.SessionID(); err != nil || s == 0 {
		return false
	}
	if winutil.Elevated() {
		winutil.MessageBox("OhMyTai", say(notElevated), winutil.MBOK|winutil.MBIconWarning)
		return false
	}
	return true
}

var bgMutex *instance.Mutex

// Elect creates the background election mutex and keeps it.
func Elect() (bool, error) {
	sid, err := winutil.UserSID()
	if err != nil {
		return false, err
	}
	m, owned, err := instance.Create(instance.BgName(sid))
	if err != nil {
		return false, err
	}
	if owned {
		bgMutex = m
	} else {
		m.Release()
	}
	return owned, nil
}

// Activate sends ui.show over -ctl within 5 s (§6.1 item 3, §6.2).
func Activate() (int, bool) {
	sid, err := winutil.UserSID()
	if err != nil {
		return ExitActivateErr, false
	}
	session, _ := winutil.SessionID()
	img, _ := winutil.ImagePath()
	conn, pid, err := ipc.DialPipe(ipc.PipeName(sid, session, ipc.PipeCtl), 5*time.Second, session, img)
	if err != nil {
		if errors.Is(err, ipc.ErrIdentity) {
			winutil.MessageBox("OhMyTai", say(strangerAnswer), winutil.MBOK|winutil.MBIconError)
			return ExitActivateErr, false
		}
		if !instance.Exists(instance.BgName(sid)) {
			return ExitActivateErr, true // the background is gone: elect again
		}
		winutil.MessageBox("OhMyTai", say(noAnswer), winutil.MBOK|winutil.MBIconWarning)
		return ExitActivateErr, false
	}
	winutil.AllowForeground(pid)
	c, err := ipc.Dial(conn, ipc.RoleActivate, Build, ipc.CtlLimits().MaxOutRes, nil)
	if err != nil {
		var bye *ipc.ErrBye
		if errors.As(err, &bye) && bye.Code == "build_mismatch" {
			winutil.MessageBox("OhMyTai", say(otherRunning), winutil.MBOK|winutil.MBIconWarning)
		}
		return ExitActivateErr, false
	}
	defer c.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	raw, e := c.Call(ctx, "ui.show", struct{}{})
	if e != nil {
		if e.Code == ipc.CodeUnavailable {
			winutil.MessageBox("OhMyTai", say(quitting), winutil.MBOK|winutil.MBIconInfo)
			return ExitOK, false
		}
		return ExitActivateErr, false
	}
	var r struct {
		Action string `json:"action"`
	}
	_ = json.Unmarshal(raw, &r)
	if r.Action == "stopping" {
		winutil.MessageBox("OhMyTai", say(quitting), winutil.MBOK|winutil.MBIconInfo)
	}
	return ExitOK, false
}
