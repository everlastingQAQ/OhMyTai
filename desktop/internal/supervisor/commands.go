package supervisor

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"strings"
	"time"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/backend/collector"
	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/pause"
	"ohmytai/desktop/internal/settings"
)

func in(ph string, set ...string) bool { return slices.Contains(set, ph) }

// ---------- consent (340 §6.1) ----------

// ConsentGrant is the only way out of consent_needed. It checks phase,
// statusRev, text version and the requested scope, saves the consent with
// the "start recording" preference, and only then opens.
func (c Control) ConsentGrant(statusRev uint64, textVersion int) (uint64, *ipc.Error) {
	s := c.sup
	v, e := c.call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, rev := s.st.Phase, s.st.StatusRev
		set := s.set.Clone()
		s.mu.Unlock()
		if ph != ConsentNeeded {
			return nil, ipc.Unavailable(ph)
		}
		if statusRev != rev || textVersion != settings.ConsentTextVersion {
			return nil, &ipc.Error{Code: ipc.CodeConflict, Extra: map[string]any{"statusRev": rev}}
		}
		if !set.CanStart() {
			return nil, ipc.E(ipc.CodeNoApps, false)
		}
		set.Consent = settings.Consent{Granted: true, At: s.d.Now().Format(time.RFC3339), TextVersion: settings.ConsentTextVersion}
		set.Paused = true // until the grant is accepted (saveAccepted)
		if revoked := c.expired(); revoked != nil {
			return nil, revoked
		}
		saved, err := s.save(set)
		if err != nil {
			return nil, ipc.E(ipc.CodeStorage, true)
		}
		if revoked := c.expired(); revoked != nil {
			s.rollback(saved.Rev)
			return nil, revoked
		}
		grant := &pendingGrant{control: c, saved: saved, done: make(chan *ipc.Error, 1)}
		if !s.beginOpen(grant) {
			s.rollback(saved.Rev)
			return nil, ipc.Unavailable(s.Status().Phase)
		}
		return grant, nil
	})
	if e != nil {
		return 0, e
	}
	// Keep the request live through Open and Start. The loop never waits
	// for those operations and Stop can interrupt either of them.
	select {
	case err := <-v.(*pendingGrant).done:
		if err != nil {
			return 0, err
		}
		return s.Status().StatusRev, nil
	case <-c.request.Done():
		return 0, c.expired()
	case <-c.connection.Done():
		return 0, c.expired()
	case <-s.stopBegan:
		return 0, ipc.Unavailable(Stopping)
	}
}

// ---------- pause and resume (340 §6.7, §8.4) ----------

type PauseResult struct {
	Paused     bool   `json:"paused"`
	CaptureRev uint64 `json:"captureRev"`
	Saved      bool   `json:"saved"`
	// Resumes says when the pause ends; empty: it has no end.
	Resumes string `json:"resumes,omitempty"`
}

// SetPaused applies a pause preference with a captureRev precondition: a
// pause without an end, or going on.
func (c Control) SetPaused(paused bool, baseRev uint64) (PauseResult, *ipc.Error) {
	return c.setPaused(paused, pause.Open, baseRev)
}

// PauseFor is a pause of the length chosen, also while already paused.
func (c Control) PauseFor(choice pause.Choice, baseRev uint64) (PauseResult, *ipc.Error) {
	if !choice.Valid() {
		return PauseResult{}, ipc.E(ipc.CodeBadRequest, false)
	}
	return c.setPaused(true, choice, baseRev)
}

// Pause revokes samples first and then saves; a failed save keeps the pause
// (saved:false, retried). Resume saves first and resumes only on success.
func (c Control) setPaused(paused bool, choice pause.Choice, baseRev uint64) (PauseResult, *ipc.Error) {
	s := c.sup
	v, e := c.call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, cur, crev, sess := s.st.Phase, s.st.Paused, s.st.CaptureRev, s.sess
		unsaved, ending := s.unsaved, s.end != nil
		s.mu.Unlock()
		if !in(ph, Recording, Paused) || sess == nil {
			return nil, ipc.Unavailable(ph)
		}
		if paused == cur && choice == pause.Open && (!paused || !ending) {
			return PauseResult{Paused: cur, CaptureRev: crev, Saved: !unsaved}, nil
		}
		if baseRev != crev {
			return nil, &ipc.Error{Code: ipc.CodeConflict, Extra: map[string]any{"captureRev": crev, "paused": cur}}
		}
		if revoked := c.expired(); revoked != nil {
			return nil, revoked
		}
		if !paused {
			out, e := s.resumeRecording(c)
			if e != nil {
				return nil, e
			}
			return out, nil
		}
		return s.startPause(choice, sess), nil
	})
	if e != nil {
		return PauseResult{}, e
	}
	return v.(PauseResult), nil
}

// startPause runs on the loop.
func (s *Supervisor) startPause(choice pause.Choice, sess *collector.Session) PauseResult {
	s.mu.Lock()
	set := s.set.Clone()
	s.mu.Unlock()
	set.Paused = true
	sess.Pause()
	s.holdPause(true) // a kill from here on starts paused
	s.art.clear()
	s.icons.bump()
	s.prefetch.reset()
	s.dropEnd() // of the pause before
	saved, err := s.save(set)
	s.mu.Lock()
	s.set.Paused = true
	if err == nil {
		s.set = saved
	}
	s.mu.Unlock()
	if err != nil {
		s.markUnsaved(true)
	} else {
		if s.d.Zone != nil {
			loc, _ := s.d.Zone.Current()
			if end, ok := pause.New(choice, s.d.Now(), loc); ok {
				s.keepEnd(end, saved)
			}
		}
		s.clearUnsaved()
	}
	var out PauseResult
	s.update(func(st *Status) {
		st.Paused, st.Phase = true, Paused
		st.Overdue, st.Resumes = false, s.resumesLocked()
		st.CaptureRev++
		out = PauseResult{Paused: true, CaptureRev: st.CaptureRev, Saved: err == nil, Resumes: st.Resumes}
	})
	s.checkPause() // sets the timer
	return out
}

// resumeRecording runs on the loop, while paused with a session.
func (s *Supervisor) resumeRecording(c Control) (PauseResult, *ipc.Error) {
	s.mu.Lock()
	set, sess := s.set.Clone(), s.sess
	s.mu.Unlock()
	set.Paused = false
	// Not s.save: the end goes only once recording is sure to go on.
	saved, err := s.d.Settings.Save(set)
	if err != nil {
		return PauseResult{}, ipc.E(ipc.CodeStorage, true)
	}
	s.mu.Lock()
	if revoked := c.expired(); revoked != nil {
		s.mu.Unlock()
		s.rollback(saved.Rev)
		return PauseResult{}, revoked
	}
	sess.Resume()
	s.set = saved
	s.mu.Unlock()
	s.dropEnd()
	s.clearUnsaved()
	var out PauseResult
	s.update(func(st *Status) {
		st.Paused, st.Phase = false, Recording
		st.Overdue = false
		s.clearLastRunLocked(st)
		st.CaptureRev++
		out = PauseResult{Paused: false, CaptureRev: st.CaptureRev, Saved: true}
	})
	return out, nil
}

// markUnsaved records that settings.json is behind and schedules a retry.
func (s *Supervisor) markUnsaved(mayBePause bool) {
	s.mu.Lock()
	was := s.unsaved
	s.unsaved = true
	s.mu.Unlock()
	s.holdPause(mayBePause)
	s.update(func(st *Status) { st.Settings = "unsaved" })
	if !was {
		s.after(s.d.T.SettingsRetry, event{kind: "settings-retry"})
	}
}

func (s *Supervisor) clearUnsaved() {
	s.mu.Lock()
	was := s.unsaved
	s.unsaved = false
	s.mu.Unlock()
	s.releasePause()
	if was {
		s.update(func(st *Status) { st.Settings = "ok" })
	}
}

// retrySave runs every SettingsRetry while the preference is unsaved, or the
// run marker is still to be released.
func (s *Supervisor) retrySave() {
	s.mu.Lock()
	if !s.unsaved && !s.holding {
		s.mu.Unlock()
		return
	}
	if s.storageUnsafe || s.busyOp != "" {
		s.mu.Unlock()
		s.after(s.d.T.SettingsRetry, event{kind: "settings-retry"})
		return
	}
	if !s.unsaved {
		s.mu.Unlock()
		s.releasePause()
		return
	}
	set := s.set.Clone()
	s.mu.Unlock()
	saved, err := s.save(set)
	if err != nil {
		s.holdPause(false)
		s.after(s.d.T.SettingsRetry, event{kind: "settings-retry"})
		return
	}
	s.mu.Lock()
	s.set = saved
	s.mu.Unlock()
	s.clearUnsaved()
}

// ---------- settings (340 §9.2) ----------

// AppPatch is the original basename-only list format.
type AppPatch struct {
	Exe      string `json:"exe"`
	Name     string `json:"name"`
	Category string `json:"category"`
}

// A patch is exactly one action, fenced by the settings revision.
type Patch struct {
	Categories *CategoryChange `json:"categories,omitempty"`
	Category   *CategoryEdit   `json:"category,omitempty"`
	Scope      *ScopePatch     `json:"scope,omitempty"`
	Group      *GroupChange    `json:"group,omitempty"`
	Change     *AppChange      `json:"change,omitempty"`
	Apps       *[]AppPatch     `json:"apps,omitempty"`
	Autostart  *bool           `json:"autostart,omitempty"`
}

type SettingsView struct {
	Rev      uint64            `json:"rev"`
	Settings settings.Settings `json:"settings"`
}

func (s *Supervisor) SettingsGet() (SettingsView, *ipc.Error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.settingsReady || s.st.Phase == Starting || s.st.Phase == Standby {
		return SettingsView{}, ipc.Unavailable(s.st.Phase)
	}
	return SettingsView{Rev: s.set.Rev, Settings: s.set.Public()}, nil
}

type UpdateResult struct {
	Rev           uint64 `json:"rev"`
	Reconfiguring bool   `json:"reconfiguring"`
}

// SettingsUpdate applies a patch under optimistic concurrency. Catalog
// changes while recording reopen the Store (rules are copied on Open), except
// those of categories alone: the page applies an app's category to all of
// its history, whatever was stored.
func (c Control) SettingsUpdate(rev uint64, p Patch) (UpdateResult, *ipc.Error) {
	s := c.sup
	v, e := c.call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, sess := s.st.Phase, s.sess
		beforeSet := s.set.Clone()
		set := beforeSet.Clone()
		timed := s.end != nil
		s.mu.Unlock()
		if !in(ph, ConsentNeeded, Recording, Paused, ConfigError) {
			return nil, ipc.Unavailable(ph)
		}
		if ph == ConsentNeeded && p.Autostart != nil {
			return nil, ipc.Unavailable(ph)
		}
		if rev != set.Rev {
			return nil, &ipc.Error{Code: ipc.CodeConflict, Extra: map[string]any{"rev": set.Rev}}
		}
		if !p.ValidShape() {
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		reopen := false
		if p.Scope != nil {
			if !p.Scope.apply(&set) {
				return nil, ipc.E(ipc.CodeInvalid, false)
			}
			reopen = true
		}
		if p.Change != nil {
			before := slices.Clone(set.Apps)
			if !p.Change.apply(&set, c.sup.language()) {
				return nil, ipc.E(ipc.CodeInvalid, false)
			}
			sameName := func(a, b settings.App) bool { return a.Name == b.Name }
			reopen = p.Change.Action != "edit" || !slices.EqualFunc(before, set.Apps, sameName)
		}
		if p.Group != nil {
			if !p.Group.apply(&set, c.sup.namesIndex()) {
				return nil, ipc.E(ipc.CodeInvalid, false)
			}
			reopen = true
		}
		if p.Categories != nil && !p.Categories.apply(&set) {
			return nil, ipc.E(ipc.CodeInvalid, false)
		}
		if p.Category != nil {
			edit, ok := p.Category.inStoredWords(set, c.sup.language())
			if !ok || !edit.apply(&set) {
				return nil, ipc.E(ipc.CodeInvalid, false)
			}
		}
		if p.Apps != nil {
			// A legacy replace-all command must never erase an exclusion,
			// a precise identity, or a learned row.
			old := map[string]settings.App{}
			for _, a := range set.Apps {
				if a.Policy != "Standard" || a.ID != "" || a.Source != "user" {
					return nil, ipc.E(ipc.CodeInvalid, false)
				}
				old[strings.ToLower(a.Exe)] = a
			}
			next := make([]settings.App, 0, len(*p.Apps))
			for _, a := range *p.Apps {
				row := settings.App{Exe: a.Exe, Name: a.Name, Category: a.Category, Policy: "Standard", Source: "user"}
				if prev, ok := old[strings.ToLower(a.Exe)]; ok && (prev.Name != a.Name || prev.Record != "") {
					row.Record = prev.StorageKey()
				}
				next = append(next, row)
			}
			if len(next) == 0 && (ph != ConsentNeeded || len(set.Apps) > 0) {
				return nil, ipc.E(ipc.CodeNoApps, false)
			}
			reopen = !slices.Equal(next, set.Apps)
			set.Apps = next
		}
		if err := set.Validate(); err != nil {
			return nil, ipc.E(ipc.CodeInvalid, false)
		}
		restricts := p.Change != nil && p.Change.Action == "exclude" || p.Group != nil && p.Group.Action == "exclude" ||
			p.Scope != nil && p.Scope.Mode == settings.Selected
		committed := false
		switch {
		case restricts && ph == Recording && sess != nil:
			sess.Pause()
			s.holdPause(true)
			s.art.clear()
			s.icons.bump()
			s.prefetch.reset()
			defer func() {
				if !committed {
					s.pauseOnEditFailure()
				}
			}()
		case restricts && timed:
			// This pause would go on into recording by itself.
			defer func() {
				if !committed {
					s.endOnEditFailure()
				}
			}()
		}
		rules := rulesFor(set)
		probe, err := activity.Open(":memory:", rules)
		if err != nil && !errors.Is(err, activity.ErrCloseFailed) {
			return nil, ipc.E(ipc.CodeInvalid, false)
		}
		if err != nil || closeStore(probe, s.d.T.WaitStep) != nil {
			// An unproven close is terminal, even during rule validation.
			s.mu.Lock()
			s.closeFailed = true
			live := s.store != nil
			s.mu.Unlock()
			if live {
				s.closeAsync("close_failed")
			} else {
				s.setPhase(StorageError, "close_failed")
			}
			return nil, ipc.E(ipc.CodeStorage, false)
		}
		if revoked := c.expired(); revoked != nil {
			return nil, revoked
		}
		previous := set.Autostart
		if p.Autostart != nil {
			if s.d.Autostart == nil {
				return nil, ipc.E(ipc.CodeStorage, true)
			}
			set.Autostart = *p.Autostart
		}
		s.keepUncategorized(uncategorizedByHand(beforeSet, set, p))
		saved, err := s.save(set)
		if err != nil {
			return nil, ipc.E(ipc.CodeStorage, true)
		}
		if revoked := c.expired(); revoked != nil {
			s.rollback(saved.Rev)
			return nil, revoked
		}
		if p.Autostart != nil {
			if err := c.applyAutostart(previous, set.Autostart, saved.Rev); err != nil {
				return nil, err
			}
		}
		s.mu.Lock()
		s.set = saved
		s.mu.Unlock()
		if removeIcons := disallowedIconKeys(beforeSet, saved); len(removeIcons) > 0 {
			s.art.clear()
			s.icons.delete(removeIcons...)
			s.prefetch.reset()
		}
		s.clearUnsaved()
		s.update(func(st *Status) {
			if p.Autostart != nil {
				st.AutostartState = ""
			}
			s.applySettingsLocked(st, saved)
		})
		committed = true
		re := false
		switch {
		case reopen && in(ph, Recording, Paused):
			re = true
			s.closeAsync("reopen")
		case ph == ConfigError:
			re = true
			s.beginOpen(nil)
		}
		return UpdateResult{Rev: saved.Rev, Reconfiguring: re}, nil
	})
	if e != nil {
		return UpdateResult{}, e
	}
	return v.(UpdateResult), nil
}

// ---------- notices ----------

func (s *Supervisor) clearLastRunLocked(st *Status) {
	s.unclean = false
	st.Unclean, st.Held = false, false
	if st.LastExit != nil && *st.LastExit != "ok" {
		st.LastExit = nil
		st.LastLost, st.LastUnconfirmed = 0, 0
	}
}

func writeOngoing(w WriteView) bool {
	return w.State == "failed" || w.State == "verifying" || w.Full || w.State == "full" || w.Near || w.Class == "full" || w.Delayed
}

// DismissNotice hides a finished notice in memory only. It never writes to
// disk, changes settings, resumes capture, or alters the counts kept for exit.
func (c Control) DismissNotice(kind string, lost, unconfirmed int) (uint64, *ipc.Error) {
	s := c.sup
	v, e := c.call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, rev := s.st.Phase, s.st.StatusRev
		settingsState, settled, w := s.st.Settings, s.st.Settled, s.st.Write
		namesState, correctionsState := s.st.Names, s.st.Corrections
		seenLost, seenUnc := s.st.SeenLost, s.st.SeenUnconfirmed
		hasLast := s.st.Unclean || s.st.Held || (s.st.LastExit != nil && *s.st.LastExit != "ok")
		s.mu.Unlock()
		if in(ph, Starting, Standby, Stopping) {
			return nil, ipc.Unavailable(ph)
		}
		changed := false
		switch kind {
		case "last":
			changed = hasLast
		case "reset":
			changed = settingsState == "reset"
		case "names":
			changed = namesState != ""
		case "corrections":
			changed = correctionsState != ""
		case "settled":
			changed = settled != ""
		case "write":
			if lost < 0 || unconfirmed < 0 || (lost == 0 && unconfirmed == 0) {
				return nil, ipc.E(ipc.CodeBadRequest, false)
			}
			// Do not hide a live write fault or a loss reported after the page rendered.
			if writeOngoing(w) || lost != w.Lost || unconfirmed != w.Unconfirmed {
				return nil, &ipc.Error{Code: ipc.CodeConflict, Extra: map[string]any{"statusRev": rev}}
			}
			changed = seenLost != lost || seenUnc != unconfirmed
		default:
			return nil, ipc.E(ipc.CodeBadRequest, false)
		}
		if !changed {
			return rev, nil
		}
		s.update(func(st *Status) {
			switch kind {
			case "last":
				s.clearLastRunLocked(st)
			case "reset":
				if st.Settings == "reset" {
					st.Settings = "ok"
				}
			case "names":
				st.Names = ""
			case "corrections":
				st.Corrections = ""
			case "settled":
				st.Settled = ""
			case "write":
				st.SeenLost, st.SeenUnconfirmed = lost, unconfirmed
			}
		})
		return s.Status().StatusRev, nil
	})
	if e != nil {
		return 0, e
	}
	return v.(uint64), nil
}

// ---------- retry ----------

// Retry leaves an error phase. It is accepted and its outcome is published
// through status.
func (c Control) Retry(statusRev uint64) (uint64, *ipc.Error) {
	s := c.sup
	v, e := c.call(func() (any, *ipc.Error) {
		s.mu.Lock()
		ph, rev, from, busy, st, failed := s.st.Phase, s.st.StatusRev, s.retryFrom, s.busyOp, s.store, s.closeFailed
		s.mu.Unlock()
		if !in(ph, SourceError, StorageError, RecoveryNeed, ConfigError) || busy != "" || failed {
			return nil, ipc.Unavailable(ph)
		}
		if statusRev != rev {
			return nil, &ipc.Error{Code: ipc.CodeConflict, Extra: map[string]any{"statusRev": rev}}
		}
		switch {
		case ph == SourceError && st != nil:
			s.mu.Lock()
			s.srcFails = nil
			s.mu.Unlock()
			s.restartSession()
		case from == "start":
			s.startup()
		default:
			s.beginOpen(nil)
		}
		return s.Status().StatusRev, nil
	})
	if e != nil {
		return 0, e
	}
	return v.(uint64), nil
}

// ---------- day.read (02-ipc §5.2) ----------

var dateRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)

// ReadDay reads one V2 day through the read gate.
func (s *Supervisor) ReadDay(ctx context.Context, date string, zoneRev uint64) (ReadResult, *ipc.Error) {
	if _, ok := civil(date); !ok {
		return ReadResult{}, ipc.E(ipc.CodeBadDate, false)
	}
	r, e := s.reader(zoneRev)
	if e != nil {
		return ReadResult{}, e
	}
	x := s.namesIndex()
	d, v, catalog, e := r.day(ctx, date)
	if e != nil {
		return ReadResult{}, e
	}
	present(&d, x, catalog)
	return ReadResult{ZoneRev: r.rev, DataRev: v, StoreGen: r.gen, Day: d, Corrected: correctedParts(d.Snapshot.Corrected, x, catalog)}, nil
}

func (s *Supervisor) readError(err error) *ipc.Error {
	switch {
	case errors.Is(err, errGateClosed), errors.Is(err, activity.ErrClosed):
		return ipc.Unavailable(s.Status().Phase)
	case errors.Is(err, errGateBusy), errors.Is(err, activity.ErrBusy):
		return ipc.E(ipc.CodeBusy, true)
	case errors.Is(err, errGateTime), errors.Is(err, context.DeadlineExceeded):
		return ipc.E(ipc.CodeTimeout, true)
	case errors.Is(err, context.Canceled):
		return ipc.E(ipc.CodeCanceled, false)
	case errors.Is(err, dayview.ErrDate):
		return ipc.E(ipc.CodeBadDate, false)
	case errors.Is(err, activity.ErrIncompatible):
		return ipc.E(ipc.CodeIncompatible, false)
	case errors.Is(err, activity.ErrUntrusted):
		return ipc.E(ipc.CodeBusy, true)
	}
	return ipc.E(ipc.CodeStorage, true)
}

// ---------- normal exit (340 §6.4 with README §2 errata) ----------

// stopSequence runs on the loop after Stop. It waits for any helper that
// owns resources, then drains with the shared shutdown, saves the
// preference and last-exit under the lock, and releases the lock last.
func (s *Supervisor) stopSequence() Result {
	for {
		s.mu.Lock()
		busy := s.busyOp
		s.mu.Unlock()
		if busy == "" {
			break
		}
		e := <-s.events
		switch e.kind {
		case "prepared":
			s.onPrepared(e)
		case "opened":
			s.onOpened(e)
		case "restarted":
			s.onRestarted(e)
		case "closed":
			s.onClosed(e)
		case "swapped":
			s.onSwapped(e)
		}
	}
	s.mu.Lock()
	sess, st, g, observed := s.sess, s.store, s.gate, s.observed
	t := s.d.T
	if s.endSession && t.StopReadWait > 500*time.Millisecond {
		t.StopReadWait = 500 * time.Millisecond
	}
	s.mu.Unlock()
	progress := func(step string) {
		if step == "read_stalled" {
			s.mu.Lock()
			s.readStall = true
			s.mu.Unlock()
			return
		}
		s.update(func(x *Status) { v := step; x.Stop = &v })
	}
	_, cerr := shutdown(sess, st, g, t, progress, observed)
	s.flushDiscoveries()
	s.prefetch.wait()
	s.mu.Lock()
	s.closeFailed = s.closeFailed || cerr != nil
	res := Result{ReadStalled: s.readStall, SystemEnd: s.endSession}
	switch {
	case s.closeFailed:
		res.Code, res.Reason = 12, "close_failed"
	case s.writeFailed:
		res.Code, res.Reason = 10, "write_failed"
	case s.sourceFailed:
		res.Code, res.Reason = 11, "source_failed"
	default:
		res.Reason = "ok"
	}
	closed := !s.closeFailed
	held, rel, set, unsaved, owned := s.lockHeld, s.release, s.set.Clone(), s.unsaved, s.markerOwned && !s.storageUnsafe
	s.mu.Unlock()
	if !held {
		// Standby or never locked: write nothing shared (README §2).
		return res
	}
	release := func() {
		if closed && rel != nil {
			// The UI pipe can outlive ownership of the settings file.
			s.mu.Lock()
			s.settingsReady = false
			s.mu.Unlock()
			_ = rel()
		}
	}
	if !owned {
		release()
		return res
	}
	if !unsaved {
		s.releasePause() // one more try; the marker stays if the close is unproven
	} else if _, err := s.save(set); err == nil {
		unsaved = false
		s.clearUnsaved()
	} else {
		s.holdPause(false)
	}
	s.mu.Lock()
	pauseMissing := unsaved && s.holding
	s.mu.Unlock()
	le := s.exitRecord(res, pauseMissing)
	s.exitMu.Lock()
	leErr := s.d.State.WriteLastExit(le)
	s.exitFinal = true
	s.exitMu.Unlock()
	// The record says whether a pause is missing, so the marker has done.
	if closed && leErr == nil {
		_ = s.d.State.ClearMarker()
	}
	s.d.Logf("exit code=%d reason=%s stalled=%v", res.Code, res.Reason, res.ReadStalled)
	release() // last: hand over the cross-session lock
	s.update(func(x *Status) { v := "done"; x.Stop = &v })
	return res
}
