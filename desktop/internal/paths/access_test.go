package paths

import "testing"

const testSID = "S-1-5-21-1-2-3-1001"

func TestPrivateACL(t *testing.T) {
	user := grant{testSID, fullControl, inheritBoth}
	system := grant{systemSID, fullControl, inheritBoth}
	root := []grant{user, system}
	for _, tc := range []struct {
		name                 string
		owner                string
		dir, root, protected bool
		acl                  []grant
		want                 bool
	}{
		{"private", testSID, true, true, true, root, true},
		{"reversed", testSID, true, true, true, []grant{system, user}, true},
		{"unknown-owner", "", true, true, true, root, false},
		{"other-owner", systemSID, true, true, true, root, false},
		{"unknown-acl", testSID, true, true, true, nil, false},
		{"extra", testSID, true, true, true, []grant{user, system, {"S-1-1-0", 1, 0}}, false},
		{"duplicate", testSID, true, true, true, []grant{user, user}, false},
		{"system-only", testSID, true, true, true, []grant{system}, false},
		{"everyone", testSID, true, true, true, []grant{system, {"S-1-1-0", fullControl, inheritBoth}}, false},
		{"parent-may-grant", testSID, true, true, false, root, false},
		{"inherited-root", testSID, true, true, true, []grant{user, {systemSID, fullControl, inheritBoth | inherited}}, false},
		{"no-propagate", testSID, true, true, true, []grant{system, {testSID, fullControl, inheritBoth | 4}}, false},
		{"partial", testSID, true, true, true, []grant{system, {testSID, 1, inheritBoth}}, false},
		{"inherit-only", testSID, true, true, true, []grant{system, {testSID, fullControl, inheritBoth | 8}}, false},
		{"inherited-subdir", testSID, true, false, false, []grant{{testSID, fullControl, inheritBoth | inherited}, {systemSID, fullControl, inheritBoth | inherited}}, true},
		{"inherited-file", testSID, false, false, false, []grant{{testSID, fullControl, inherited}, {systemSID, fullControl, inherited}}, true},
		{"unpropagated-dir", testSID, true, false, true, []grant{{testSID, fullControl, 0}, {systemSID, fullControl, 0}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := privateACL(testSID, tc.owner, tc.dir, tc.root, tc.protected, tc.acl); got != tc.want {
				t.Fatalf("private=%v", got)
			}
		})
	}
	if privateACL("", "", true, true, true, root) || privateACL(systemSID, systemSID, true, true, true, root) {
		t.Fatal("unknown identity accepted")
	}
}
