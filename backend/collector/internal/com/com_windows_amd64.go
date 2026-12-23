// Package com contains the small Windows amd64 ABI shared by the two MTA
// workers. An Object is an owned native interface pointer, never a Go vtable.
package com

import (
	"context"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	Base         = windows.NewLazySystemDLL("combase.dll")
	initialize   = Base.NewProc("RoInitialize")
	uninitialize = Base.NewProc("RoUninitialize")
	ole          = windows.NewLazySystemDLL("ole32.dll")
	enable       = ole.NewProc("CoEnableCallCancellation")
	disable      = ole.NewProc("CoDisableCallCancellation")
	cancel       = ole.NewProc("CoCancelCall")
)

// Call Initialize and Finish on the same locked thread, including S_FALSE.
func Initialize() bool { r, _, _ := initialize.Call(1); return int32(r) >= 0 }
func Finish()          { uninitialize.Call() }

// Interruptible requests best-effort cancellation of a pending synchronous
// COM proxy call. The callback finishes before the OS thread can be reused.
// In-process providers may ignore cancellation, so the scheduler also drops
// expired responses without waiting for this worker.
func Interruptible(ctx context.Context) func() {
	hr, _, _ := enable.Call(0)
	if int32(hr) < 0 {
		return func() {}
	}
	id := windows.GetCurrentThreadId()
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() {
		defer close(done)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		if Initialize() {
			defer Finish()
			cancel.Call(uintptr(id), 0)
		}
	})
	return func() {
		if !stop() {
			<-done
		}
		disable.Call(0)
	}
}

type Object struct{ table *[96]uintptr }

// Keep pointer arguments in the heap and live across the entire foreign call.
//
//go:uintptrescapes
func (o *Object) Call(slot int, args ...uintptr) bool {
	if o == nil {
		return false
	}
	argv := make([]uintptr, 1+len(args))
	argv[0] = uintptr(unsafe.Pointer(o))
	copy(argv[1:], args)
	hr, _, _ := syscall.SyscallN(o.table[slot], argv...)
	return int32(hr) >= 0
}

func (o *Object) Release() {
	if o != nil {
		o.Call(2)
	}
}

func (o *Object) Get(slot int) *Object {
	var child *Object
	if !o.Call(slot, uintptr(unsafe.Pointer(&child))) {
		return nil
	}
	return child
}

func (o *Object) Int(slot int) (int32, bool) {
	var v int32
	ok := o.Call(slot, uintptr(unsafe.Pointer(&v)))
	return v, ok
}

func (o *Object) Is(slot int, want int32) bool {
	v, ok := o.Int(slot)
	return ok && v == want
}
