package media

import (
	"unsafe"

	"golang.org/x/sys/windows"
	"ohmytai/backend/collector/internal/com"
)

// Two static, agile, process-lifetime IUnknown delegates. No heap pointers,
// session data or Go closures are handed to WinRT. Invocations are coalesced
// wakeups only, so a racing final callback cannot assert playback.
var (
	Changed = make(chan struct{}, 1)
	methods = [4]uintptr{windows.NewCallback(query), windows.NewCallback(ref), windows.NewCallback(ref), windows.NewCallback(invoke)}
	// WinRT TypedEventHandler<Session, PlaybackInfoChangedEventArgs>
	playbackChanged = delegate{table: &methods, iid: windows.GUID{Data1: 0x2bdf1426, Data2: 0xd41f, Data3: 0x5896, Data4: [8]byte{0x89, 0x7f, 0xef, 0xc0, 0xb0, 0xfa, 0x73, 0x92}}}
	// WinRT TypedEventHandler<SessionManager, SessionsChangedEventArgs>
	sessionsChanged = delegate{table: &methods, iid: windows.GUID{Data1: 0x2e2a8630, Data2: 0xdc8c, Data3: 0x530a, Data4: [8]byte{0x97, 0x46, 0xbc, 0x98, 0x4d, 0x4b, 0x02, 0x9e}}}
	unknown         = windows.GUID{Data4: [8]byte{0xc0, 0, 0, 0, 0, 0, 0, 0x46}}
	agile           = windows.GUID{Data1: 0x94ea2b94, Data2: 0xe9cc, Data3: 0x49e0, Data4: [8]byte{0xc0, 0xff, 0xee, 0x64, 0xca, 0x8f, 0x5b, 0x90}}
)

type delegate struct {
	table *[4]uintptr
	iid   windows.GUID
	slot  registration
}

func query(self *delegate, id *windows.GUID, out **delegate) uintptr {
	if out == nil || id == nil {
		return 0x80004003
	}
	*out = nil
	if *id != unknown && *id != agile && *id != self.iid {
		return 0x80004002
	}
	*out = self
	return 0
}
func ref(uintptr) uintptr { return 2 }
func invoke(self *delegate, _, _ uintptr) uintptr {
	if !self.slot.active() {
		return 0
	}
	select {
	case Changed <- struct{}{}:
	default:
	}
	return 0
}

type subscription struct {
	source *com.Object
	remove int
	cookie int64
	slot   *registration
}

func (s *subscription) watch(o *com.Object, slot int, d *delegate) {
	if s.source == o {
		return
	}
	s.clear()
	if o == nil || !d.slot.reserve() {
		return
	}
	var cookie int64
	if o.Call(slot, uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(&cookie))) {
		o.Call(1)
		*s = subscription{o, slot + 1, cookie, &d.slot}
	} else {
		d.slot.finish(false)
	}
}
func (s *subscription) clear() {
	if s.source != nil {
		removed := s.source.Call(s.remove, uintptr(s.cookie))
		s.slot.finish(removed)
		s.source.Release()
		*s = subscription{}
	}
}
