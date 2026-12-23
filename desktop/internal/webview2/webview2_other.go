//go:build !windows

package webview2

// System is never available off Windows.
func System() Result { return Result{} }
