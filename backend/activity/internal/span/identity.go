package span

import (
	"strings"
	"unicode"
)

// NameBytes measures the original spelling before case folding, excluding .exe.
func NameBytes(s string) int {
	if len(s) >= 4 && strings.EqualFold(s[len(s)-4:], ".exe") {
		s = s[:len(s)-4]
	}
	return len(s)
}

func ValidName(s string) bool {
	s = s[:NameBytes(s)]
	if len(s) == 0 || strings.TrimSpace(s) != s {
		return false
	}
	for _, ch := range s {
		if !unicode.IsLetter(ch) && !unicode.IsDigit(ch) && !strings.ContainsRune(" _+-", ch) {
			return false
		}
	}
	return true
}

func Hostname(s string) (string, bool) {
	if s == "" {
		return "", true
	}
	s = strings.TrimSuffix(s, ".")
	if len(s) > 253 || !strings.Contains(s, ".") {
		return "", false
	}
	for label := range strings.SplitSeq(s, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return "", false
		}
		for _, ch := range label {
			if !(ch >= 'a' && ch <= 'z' || ch >= 'A' && ch <= 'Z' || ch >= '0' && ch <= '9' || ch == '-') {
				return "", false
			}
		}
	}
	s = strings.ToLower(s)
	last := s[strings.LastIndexByte(s, '.')+1]
	return s, last >= 'a' && last <= 'z'
}
