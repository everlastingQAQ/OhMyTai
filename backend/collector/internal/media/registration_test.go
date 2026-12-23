package media

import "testing"

func TestRegistrationRemainsDisabledAfterUncertainRelease(t *testing.T) {
	var slot registration
	for range 10 {
		if !slot.reserve() || !slot.active() || slot.reserve() {
			t.Fatal("duplicate or unavailable lease")
		}
		slot.finish(true)
	}
	if !slot.reserve() {
		t.Fatal("normal cleanup did not permit reuse")
	}
	slot.finish(false)
	for range 1024 {
		if slot.reserve() || slot.active() {
			t.Fatal("retained delegate was re-registered")
		}
	}
}
