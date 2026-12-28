package ui

import (
	"os"
	"strconv"
	"strings"
	"time"

	"ohmytai/desktop/internal/lang"
)

// backupExtension is backup.Extension; the window process must not link that
// package, which links the store.
const backupExtension = ".otbak"

// The names the save dialogs suggest.

func backupName(now time.Time, l lang.Lang) string {
	return backupStem.In(l) + now.Format(time.DateOnly) + backupExtension
}

// exportName takes what the page asked for; only dates become part of a name.
func exportName(kind, from, to string, l lang.Lang) string {
	name := intervalsStem.In(l)
	if kind == "daily" {
		name = dailyStem.In(l)
	}
	for i, d := range []string{from, to} {
		if _, err := time.Parse(time.DateOnly, d); err == nil && (i == 0 || d != from) {
			sep := "-"
			if i == 1 {
				sep = rangeTo.In(l)
			}
			name += sep + d
		}
	}
	return name + ".csv"
}

// saveAs is where to save when the dialog answered path. The Windows dialog is
// given the extension with its dot, so a typed name can come back ending in it
// twice, or after two dots: once is kept. A file the dialog did not ask about
// is not written over; the name then gets a number.
func saveAs(path, extension string) string {
	stem := path
	for len(stem) >= len(extension) && strings.EqualFold(stem[len(stem)-len(extension):], extension) {
		stem = strings.TrimRight(stem[:len(stem)-len(extension)], ".")
	}
	if stem == path || stem == "" || strings.HasSuffix(stem, "/") || strings.HasSuffix(stem, `\`) {
		return path // no such extension, or nothing else to the name
	}
	name := stem + path[len(path)-len(extension):]
	if name == path {
		return path
	}
	for n := 2; ; n++ {
		if _, err := os.Lstat(name); err != nil {
			return name
		}
		name = stem + " (" + strconv.Itoa(n) + ")" + extension
	}
}
