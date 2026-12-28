package collector

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/probe"
)

type Foreground = native.Foreground
type Program = native.Program
type BrowserProfile = native.Profile
type Step = native.Step

// Website says which site is in front of a browser process; see probe.Website.
type Website = probe.Website

type Config struct {
	Programs []Program
	Sites    bool
	Paused   bool

	// Resolve is a trusted, app-only alternative to Programs. It must
	// return "" for any unverified or ineligible foreground. The native
	// handle and image are borrowed for this call only.
	Resolve func(Foreground) (string, activity.Rule)
	// Website names the site in front of chrome.exe and msedge.exe, told by
	// the browser extension. nil: browsers are apps like any other.
	Website Website
	// OnFirstUse receives a newly registered key once its first winning
	// foreground span is durable. It must not block the writer.
	OnFirstUse func(string)
}

// Match is shared by the native pump and trusted synthetic sources.
func (cfg Config) Match(store *activity.Store, f Foreground) string {
	if cfg.Resolve == nil || store == nil {
		return ""
	}
	app, rule := cfg.Resolve(f)
	if app == "" || store.RegisterApp(app, rule, cfg.OnFirstUse) != nil {
		return ""
	}
	return app
}

// Start explicitly starts the Windows source. Configuration is copied.
// Check Wait even after successful startup for runtime/registration errors.
func Start(ctx context.Context, store *activity.Store, cfg Config) (*Session, error) {
	programs, err := compile(store, cfg)
	if err != nil {
		return nil, err
	}
	var lookup native.Lookup
	if cfg.Resolve != nil {
		lookup = func(f Foreground) string { return cfg.Match(store, f) }
	}
	src, err := platform(store, programs, cfg.Sites, lookup, cfg.Website)
	if err != nil {
		return nil, err
	}
	return StartSource(ctx, store, src, cfg.Paused)
}

func compile(store *activity.Store, cfg Config) (map[string]*Program, error) {
	if store == nil || len(cfg.Programs) == 0 && cfg.Resolve == nil || cfg.Resolve != nil && (len(cfg.Programs) != 0 || cfg.Sites) {
		return nil, ErrConfig
	}
	out := make(map[string]*Program)
	owners := make(map[string]string)
	for _, program := range cfg.Programs {
		key := strings.ToLower(program.Executable)
		if !utf8.ValidString(program.Executable) || len(key) <= 4 || len(key) > 255 || !strings.HasSuffix(key, ".exe") || strings.ContainsAny(key, "/\\:\x00") || out[key] != nil {
			return nil, ErrConfig
		}
		if _, _, err := store.ForegroundPolicy(program.App, ""); err != nil {
			return nil, ErrConfig
		}
		switch key {
		case "chrome.exe", "msedge.exe", "firefox.exe", "brave.exe", "opera.exe", "vivaldi.exe":
			program.Browser = true
		}
		program.MediaIDs = slices.Clone(program.MediaIDs)
		for _, id := range program.MediaIDs {
			if id == "" || !utf8.ValidString(id) || len(id) > 256 || strings.ContainsAny(id, "/\\\x00") || owners[id] != "" {
				return nil, ErrConfig
			}
			owners[id] = key
		}
		if program.Site != nil {
			profile := *program.Site
			if !program.Browser || !validPath(profile.Normal, true) || !validPath(profile.Private, true) || !validPath(profile.Content, false) || slices.Equal(profile.Normal, profile.Private) {
				return nil, ErrConfig
			}
			profile.Normal = slices.Clone(profile.Normal)
			profile.Private = slices.Clone(profile.Private)
			profile.Content = slices.Clone(profile.Content)
			program.Site = &profile
		}
		out[key] = &program
	}
	return out, nil
}

// Never descend through documents, web content or editable controls.
// Require positive, non-localized toolbar evidence for both mode markers.
func validPath(path []Step, marker bool) bool {
	if len(path) == 0 || len(path) > 10 {
		return false
	}
	toolbar := false
	for i, s := range path {
		if !validMarker(s.Class) || !validMarker(s.ID) || s.Class == "" && s.ID == "" {
			return false
		}
		switch s.Type {
		case 50033, 50026: // Pane, Group
		case 50021:
			if !marker {
				return false
			}
			toolbar = true
		case 50000:
			return marker && toolbar && i == len(path)-1 && s.ID != ""
		default:
			return false
		}
	}
	return !marker
}

func validMarker(value string) bool {
	return len(value) <= 128 && utf8.ValidString(value) && !strings.ContainsRune(value, 0)
}
