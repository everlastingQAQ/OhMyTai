package playback

import "testing"

// The read itself, on a real Windows. Whether anything is playing is not
// something a test can assume, so only the success of the call is asserted.
func TestSystemStateCanBeRead(t *testing.T) {
	flags, ok := executionState()
	if !ok {
		t.Fatal("the execution state cannot be read")
	}
	t.Logf("execution state %#x", flags)
}
