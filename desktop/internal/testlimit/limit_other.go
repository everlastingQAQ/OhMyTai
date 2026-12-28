//go:build !linux

// Package testlimit runs a test where no file may grow past a size. Only Linux
// can; elsewhere the test is skipped.
package testlimit

import "testing"

// Run skips.
func Run(t *testing.T, _ func(t *testing.T, full func(uint64))) { t.Skip("needs a file size limit") }
