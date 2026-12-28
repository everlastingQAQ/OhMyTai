//go:build linux

// Package testlimit runs a test where no file may grow past a size, which is
// how a test sees what a full disk does to its writes. Tests only.
package testlimit

import (
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
)

const env = "OHMYTAI_TEST_FILE_LIMIT"

// Run calls f in a second process of this test binary. From the moment f
// calls full(size), writing past size bytes of any file fails.
func Run(t *testing.T, f func(t *testing.T, full func(size uint64))) {
	t.Helper()
	if os.Getenv(env) == t.Name() {
		f(t, func(size uint64) {
			signal.Ignore(syscall.SIGXFSZ)
			if err := syscall.Setrlimit(syscall.RLIMIT_FSIZE, &syscall.Rlimit{Cur: size, Max: size}); err != nil {
				t.Fatal(err)
			}
		})
		return
	}
	cmd := exec.Command(os.Args[0], "-test.run=^"+t.Name()+"$", "-test.v")
	cmd.Env = append(os.Environ(), env+"="+t.Name())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
