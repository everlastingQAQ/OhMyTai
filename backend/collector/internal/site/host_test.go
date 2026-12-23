package site

import (
	"testing"
	"unicode/utf16"
)

func TestReduceInsideCall(t *testing.T) {
	for v, w := range map[string]string{
		"https://WWW.learn.example:443/path?marker#hidden": "www.learn.example",
		"http://learn.example#marker":                      "learn.example",
		"https://learn.example?marker":                     "learn.example",
		"file:///marker":                                   "", "https://a.example@b.example/": "", "https://a.example%00/": "",
		"https://a.example:99999": "", "https://a.example\\b.example/": "", "search-marker": "",
		"https://a.example\x00marker": "", "https://a.example:": "", "chrome://marker": "",
	} {
		if got := host(utf16.Encode([]rune(v))); got != w {
			t.Fatal("unexpected reduced host")
		}
	}
}
