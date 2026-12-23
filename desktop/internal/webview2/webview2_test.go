package webview2

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestLoaderCriteria(t *testing.T) {
	reg := map[string]string{}
	dll := map[string]bool{}
	p := Probe{
		EBWebView: func(system bool, key string) (string, error) {
			h := "HKCU"
			if system {
				h = "HKLM"
			}
			return reg[h+`\`+key], nil
		},
		DLLExists: func(f string) error {
			if dll[f] {
				return nil
			}
			return os.ErrNotExist
		},
	}
	if Check(p).OK {
		t.Fatal("empty machine")
	}
	// only pv style data (no EBWebView) does not count
	stable := `Software\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	beta := `Software\Microsoft\EdgeUpdate\ClientState\{2CD8A007-E189-409D-A2C8-9AF4EF3C72AA}`
	// beta only, per user
	reg[`HKCU\`+beta] = `C:\Users\u\AppData\Local\Microsoft\EdgeWebView\Application\120.0.2210.91`
	if Check(p).OK {
		t.Fatal("DLL missing must fail")
	}
	dll[reg[`HKCU\`+beta]] = true
	r := Check(p)
	if !r.OK || r.Channel != "beta" || r.Version != "120.0.2210.91" {
		t.Fatal(r)
	}
	// too old stable is skipped, beta still wins
	reg[`HKLM\`+stable] = `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\86.0.615.9`
	dll[reg[`HKLM\`+stable]] = true
	if r := Check(p); r.Channel != "beta" {
		t.Fatal(r)
	}
	// a current stable comes first
	reg[`HKLM\`+stable] = `C:\Program Files (x86)\Microsoft\EdgeWebView\Application\86.0.616.0`
	dll[reg[`HKLM\`+stable]] = true
	if r := Check(p); !r.OK || r.Channel != "" || r.Version != "86.0.616.0" {
		t.Fatal(r)
	}
	if atLeast("bad", MinVersion) || !atLeast("86.0.616", MinVersion) || !atLeast("100.0.0.0", MinVersion) {
		t.Fatal("version parse")
	}
}

func TestVersionForms(t *testing.T) {
	for _, v := range []string{"86.0.616", "86.0.616.0 beta", "86.0.616.1 dev", "87", "120.1", "87.0.0.0 canary", "86.0.616.2147483647"} {
		if !atLeast(v, MinVersion) {
			t.Errorf("rejected %q", v)
		}
	}
	for _, v := range []string{"", "86", "86.0.615.99", "86.0.616.-1", "86.0.616.", " 87", "87..0", "87x", "87.1.2.3.4", "2147483648", "120.0.0.2147483648"} {
		if atLeast(v, MinVersion) {
			t.Errorf("accepted %q", v)
		}
	}
}

func TestProbeErrorPrecedence(t *testing.T) {
	for _, source := range []string{"registry", "dll"} {
		for _, problem := range []error{os.ErrNotExist, os.ErrPermission, errors.New("io")} {
			name := source + "/" + problem.Error()
			t.Run(name, func(t *testing.T) {
				calls := 0
				fail := func(stage string) error {
					if stage == source && calls == 1 {
						return fmt.Errorf("synthetic: %w", problem)
					}
					return nil
				}
				p := Probe{
					EBWebView: func(system bool, key string) (string, error) {
						calls++
						if key != installKey+Channels[0].GUID || system != (calls == 1) {
							t.Fatal("unexpected fallback", calls)
						}
						return `C:\Synthetic\86.0.616 beta\`, fail("registry")
					},
					DLLExists: func(string) error { return fail("dll") },
				}
				r := Check(p)
				if errors.Is(problem, os.ErrNotExist) {
					if calls != 2 || !r.OK || r.Status() != "ok" || r.Version != "86.0.616 beta" {
						t.Fatal(r, calls)
					}
				} else if calls != 1 || r.OK || !errors.Is(r.Err, problem) || r.Status() != "failed" {
					t.Fatal(r, calls)
				}
			})
		}
	}
	if (Result{}).Status() != "missing" {
		t.Fatal("absent runtime")
	}
}
