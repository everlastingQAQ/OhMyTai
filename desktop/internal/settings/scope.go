package settings

import (
	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/strictjson"
)

// Key is the policy key. Weak and legacy identities share a basename rule.
func (a App) Key() string {
	if a.ID != "" {
		return a.ID
	}
	return appid.Classic(a.Exe, "", "").ID
}

func (a App) StorageKey() string {
	if a.ID != "" {
		return "OMT-" + a.ID
	}
	if a.Record != "" {
		return a.Record
	}
	return a.Name
}

func (s Settings) Authorized() bool {
	if !s.Consent.Granted {
		return false
	}
	switch s.Mode {
	case Automatic:
		return s.Consent.TextVersion == ConsentTextVersion
	case Selected:
		return s.Consent.TextVersion == ConsentTextVersion || (len(s.Apps) > 0 && s.Consent.TextVersion == LegacyConsentVersion)
	}
	return false
}

func (s Settings) CanStart() bool {
	if s.Mode == Automatic {
		return true
	}
	for _, a := range s.Apps {
		if a.Source == "user" && a.Policy == "Standard" {
			return true
		}
	}
	return false
}

// In selected mode auto-discovered apps stay dormant until explicitly added.
func (s Settings) Allowed(a App) bool {
	return a.Policy == "Standard" && (s.Mode == Automatic || s.Mode == Selected && a.Source == "user")
}

// Legacy edits must target the same basename as Key and registry.lookup.
// Unicode case folding would also match distinct final-sigma names.
func (a App) SameExe(other string) bool {
	return a.Exe != "" && appid.Canonical(a.Exe) == appid.Canonical(other)
}

// Decode the previous schema independently. A damaged v2 record cannot
// regain authority through defaults or through the legacy decoder.
type oldSettings struct {
	Version   int     `json:"version"`
	Rev       uint64  `json:"rev"`
	Consent   Consent `json:"consent"`
	Paused    bool    `json:"paused"`
	Autostart bool    `json:"autostart"`
	Sites     Sites   `json:"sites"`
	Apps      []struct {
		Exe      string `json:"exe"`
		Name     string `json:"name"`
		Category string `json:"category"`
		Policy   string `json:"policy"`
		Source   string `json:"source"`
	} `json:"apps"`
	Domains []Domain `json:"domains"`
}

func upgrade(b []byte) (Settings, bool) {
	var v oldSettings
	if strictjson.Decode(b, &v) != nil || v.Version != 1 {
		return Settings{}, false
	}
	s := Default()
	s.Mode, s.Rev, s.Consent, s.Paused, s.Autostart, s.Sites, s.Domains = Selected, v.Rev, v.Consent, v.Paused, v.Autostart, v.Sites, v.Domains
	for _, a := range v.Apps {
		if a.Policy != "Standard" || a.Source != "user" || a.Category == Uncategorized {
			return Settings{}, false
		}
		s.Apps = append(s.Apps, App{Exe: a.Exe, Name: a.Name, Category: a.Category, Policy: a.Policy, Source: a.Source})
	}
	if !s.validDiskSettings() {
		return Settings{}, false
	}
	if s.Consent.TextVersion != LegacyConsentVersion {
		s.Consent = Consent{}
		s.Paused = true
	}
	return s, true
}
