package winutil

import "strings"

const autostartSuffix = `" --background`

// AutostartValue is the exact HKCU\...\Run\OhMyTai REG_SZ value we write.
func AutostartValue(exe string) string { return `"` + exe + autostartSuffix }

// ParseAutostart accepts only `"<drive-absolute .exe path>" --background`.
func ParseAutostart(value string) (exe string, ok bool) {
	if !strings.HasPrefix(value, `"`) || !strings.HasSuffix(value, autostartSuffix) {
		return "", false
	}
	p := value[1 : len(value)-len(autostartSuffix)]
	if !absExe(p) {
		return "", false
	}
	return p, true
}

func absExe(p string) bool {
	if len(p) < 8 || p[1] != ':' || (p[2] != '\\' && p[2] != '/') {
		return false
	}
	drive := p[0]
	if !((drive >= 'A' && drive <= 'Z') || (drive >= 'a' && drive <= 'z')) {
		return false
	}
	if strings.ContainsAny(p, "\"\r\n\t\x00") || !strings.HasSuffix(strings.ToLower(p), ".exe") {
		return false
	}
	last := max(strings.LastIndexByte(p, '\\'), strings.LastIndexByte(p, '/'))
	return len(p)-last-1 > len(".exe")
}
