//go:build !windows

package launch

// Off Windows the entry checks are inert; the exe only targets Windows.
func Precheck() bool        { return true }
func Settle() (bool, int)   { return false, 0 }
func CleanHome()            {}
func Elect() (bool, error)  { return true, nil }
func Activate() (int, bool) { return ExitActivateErr, false }
