//go:build windows

package paths

import (
	"testing"

	"golang.org/x/sys/windows"
)

// Synthetic SDDL only. No machine account, registry or real profile involved.
func TestDescriptorDecoding(t *testing.T) {
	const owner = "O:" + testSID
	const pair = "(A;OICI;FA;;;" + testSID + ")(A;OICI;FA;;;SY)"
	if privateDescriptor(nil, testSID, true, true) {
		t.Fatal("nil descriptor accepted")
	}
	for _, tc := range []struct {
		name, sddl      string
		dir, root, want bool
	}{
		{"root", owner + "D:P" + pair, true, true, true},
		{"owner", "O:SYD:P" + pair, true, true, false},
		{"absent", owner, true, true, false},
		{"unprotected", owner + "D:" + pair, true, true, false},
		{"other", owner + "D:P" + pair + "(A;OICI;FA;;;WD)", true, true, false},
		{"denial", owner + "D:P(D;OICI;FA;;;" + testSID + ")(A;OICI;FA;;;SY)", true, true, false},
		{"file", owner + "D:(A;ID;FA;;;" + testSID + ")(A;ID;FA;;;SY)", false, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sd, err := windows.SecurityDescriptorFromString(tc.sddl)
			if err != nil {
				t.Fatal(err)
			}
			if got := privateDescriptor(sd, testSID, tc.dir, tc.root); got != tc.want {
				t.Fatal("private", got)
			}
		})
	}
}
