//go:build windows

package rest

import (
	"testing"
	"unsafe"
)

func TestVMCountersEx2LayoutAndQuery(t *testing.T) {
	var vm vmCountersEx2
	if unsafe.Sizeof(uintptr(0)) == 8 {
		if got := unsafe.Sizeof(vm); got != 112 {
			t.Fatalf("sizeof(vmCountersEx2) = %d, want 112", got)
		}
		if got := unsafe.Offsetof(vm.PrivateWorkingSetSize); got != 96 {
			t.Fatalf("offsetof(PrivateWorkingSetSize) = %d, want 96", got)
		}
	}
	// Must never crash even on constrained environments like Wine.
	ws, ok := PrivateWorkingSet()
	if ok && ws == 0 {
		t.Fatal("reported ok with zero working set")
	}
}
