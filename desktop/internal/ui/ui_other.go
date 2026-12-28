//go:build !windows

// Package ui is the --ui window process; it only runs on Windows.
package ui

// Options for Run.
type Options struct {
	Build    string
	Panel    bool
	Activate func() int
}

// Run is unavailable off Windows.
func Run(Options) int { return 1 }
