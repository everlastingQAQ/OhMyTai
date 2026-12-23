// Package site reduces a verified top-level document's address to a hostname
// inside the provider call. The address is never converted to a Go string.
package site

import "strings"

// Accept only an unambiguous ASCII HTTP(S) authority. Leave final hostname
// validation and normalization to activity's policy. Never copy the tail.
func host(value []uint16) string {
	offset := 0
	for _, scheme := range []string{"https://", "http://"} {
		if len(value) < len(scheme) {
			continue
		}
		ok := true
		for i, c := range scheme {
			if value[i] != uint16(c) {
				ok = false
				break
			}
		}
		if ok {
			offset = len(scheme)
			break
		}
	}
	if offset == 0 {
		return ""
	}
	var buf [254]byte
	n, port, digits := 0, 0, 0
	hasPort := false
	for _, v := range value[offset:] {
		if v == '/' || v == '?' || v == '#' {
			break
		}
		if hasPort {
			if v < '0' || v > '9' || digits >= 5 {
				return ""
			}
			port = port*10 + int(v-'0')
			digits++
			continue
		}
		if v == ':' {
			hasPort = true
			continue
		}
		if n == len(buf) || !(v >= 'a' && v <= 'z' || v >= 'A' && v <= 'Z' || v >= '0' && v <= '9' || v == '-' || v == '.') {
			return ""
		}
		buf[n] = byte(v)
		n++
	}
	if hasPort && (digits == 0 || port > 65535) {
		return ""
	}
	return strings.ToLower(string(buf[:n]))
}
