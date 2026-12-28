//go:build devbridge

package main

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"

	"ohmytai/desktop/internal/appid"
	"ohmytai/desktop/internal/lang"
)

// No OS enumeration or real file, PID, package, icon or application data.
var fixtures = map[string]struct {
	pid uint32
	id  appid.Identity
}{
	"Editor":   {1, appid.Classic("Editor.exe", "Sample", "Editor")},
	"Chat":     {2, appid.Classic("Chat.exe", "Sample", "Chat")},
	"Private":  {3, appid.Classic("Private.exe", "Sample", "Private")},
	"Browser":  {4, appid.Classic("chrome.exe", "Sample", "Browser")},
	"Code":     {5, appid.Classic("Code.exe", "Sample", "Code")},
	"WeChat":   {6, appid.Classic("WeChat.exe", "Sample", "Chat")},
	"Portable": {7, appid.Classic("Portable.exe", "", "")},
	"Settings": {8, appid.Package("Example!Settings", "SystemSettings.exe")},
	"One":      {9, appid.Classic("Same.exe", "First", "Viewer")},
	"Two":      {10, appid.Classic("Same.exe", "Second", "Player")},
	"Preview":  {11, appid.Classic("studio.preview.exe", "", "")},
}

func fixtureChoices(l lang.Lang, names ...string) []appid.Choice {
	out := make([]appid.Choice, 0, len(names))
	for _, name := range names {
		choice := appid.SuggestChoice(fixtures[name].id, "", l)
		switch name {
		case "One":
			choice.Hint = "Viewer · Example One"
		case "Two":
			choice.Hint = "Player · Example Two"
		case "Private":
			choice.Hint = "Private preview · Sample Company"
		}
		out = append(out, *choice)
	}
	return out
}

func inspectFixture(p appid.Process) (appid.Identity, appid.Locator) {
	for _, f := range fixtures {
		if f.pid == p.PID {
			return f.id, p.Locator
		}
	}
	return appid.Identity{}, appid.Locator{}
}

func artworkFixture(id appid.Identity, l appid.Locator) appid.Artwork {
	if id != fixtures["Editor"].id || l.PID != 1 {
		return appid.Artwork{}
	}
	img := image.NewRGBA(image.Rect(0, 0, 28, 28))
	for y := 2; y < 26; y++ {
		for x := 4; x < 24; x++ {
			c := color.RGBA{76, 111, 220, 255}
			if x >= 8 && x < 20 && y >= 8 && y <= 19 && y%5 < 2 {
				c = color.RGBA{251, 251, 255, 255}
			}
			img.SetRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return appid.Artwork{}
	}
	return appid.Artwork{Label: "Sample Editor", Hint: "Editor · Synthetic Publisher", PNG: base64.StdEncoding.EncodeToString(buf.Bytes())}
}
