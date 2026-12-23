package ui

import "runtime"

// AboutInfo is the purely local build and platform metadata shown on the
// Settings page. Only a boolean HasDataDir is exposed to the page — the local
// path and Windows username never cross into WebView2.
type AboutInfo struct {
	Build      string `json:"build"`
	HasDataDir bool   `json:"hasDataDir"`
	OS         string `json:"os"`
}

var allowedLinks = map[string]string{
	"repo":     "https://github.com/everlastingQAQ/OhMyTai",
	"releases": "https://github.com/everlastingQAQ/OhMyTai/releases",
}

func aboutInfo(build, dataDir string) AboutInfo {
	if build == "" {
		build = "dev"
	}
	return AboutInfo{
		Build:      build,
		HasDataDir: dataDir != "",
		OS:         runtime.GOOS + "/" + runtime.GOARCH,
	}
}

func resolveLink(key string) (string, bool) {
	u, ok := allowedLinks[key]
	return u, ok
}
