package winutil

import "testing"

func TestParseAutostart(t *testing.T) {
	good := []struct{ in, want string }{
		{`"C:\Users\alice\Desktop\OhMyTai.exe" --background`, `C:\Users\alice\Desktop\OhMyTai.exe`},
		{`"C:\Program Files\Oh My Tai\OhMyTai.EXE" --background`, `C:\Program Files\Oh My Tai\OhMyTai.EXE`},
		{`"d:/apps/ohmytai.exe" --background`, `d:/apps/ohmytai.exe`},
	}
	for _, tc := range good {
		got, ok := ParseAutostart(tc.in)
		if !ok || got != tc.want {
			t.Errorf("ParseAutostart(%q) = (%q, %v), want (%q, true)", tc.in, got, ok, tc.want)
		}
	}
	bad := []string{
		``,
		`C:\Users\alice\OhMyTai.exe --background`,
		`"C:\Users\alice\OhMyTai.exe"`,
		`"C:\Users\alice\OhMyTai.exe" --background --extra`,
		`"C:\Users\alice\OhMyTai.exe" --ui`,
		`"C:\Users\alice\OhMyTai.exe" --background `,
		` "C:\Users\alice\OhMyTai.exe" --background`,
		`"relative\OhMyTai.exe" --background`,
		`"\\server\share\OhMyTai.exe" --background`,
		`"C:\Users\alice\OhMyTai.bat" --background`,
		`"C:\.exe" --background`,
		`"C:\a"b\OhMyTai.exe" --background`,
	}
	for _, in := range bad {
		if got, ok := ParseAutostart(in); ok {
			t.Errorf("ParseAutostart(%q) = (%q, true), want false", in, got)
		}
	}
}
