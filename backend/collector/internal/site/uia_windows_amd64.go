package site

import (
	"context"
	"slices"
	"unicode/utf8"
	"unsafe"

	"golang.org/x/sys/windows"
	"ohmytai/backend/collector/internal/com"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

var (
	create       = windows.NewLazySystemDLL("ole32.dll").NewProc("CoCreateInstance")
	ole          = windows.NewLazySystemDLL("oleaut32.dll")
	free         = ole.NewProc("SysFreeString")
	length       = ole.NewProc("SysStringLen")
	automation8  = windows.GUID{Data1: 0xe22ad333, Data2: 0xb25f, Data3: 0x460c, Data4: [8]byte{0x83, 0xd0, 0x05, 0x81, 0x10, 0x73, 0x95, 0xc9}}
	automation2  = windows.GUID{Data1: 0x34723aff, Data2: 0x0c9d, Data3: 0x49d0, Data4: [8]byte{0x98, 0x96, 0x7a, 0xb5, 0x2d, 0xf8, 0xcd, 0x8a}}
	valuePattern = windows.GUID{Data1: 0xa94cd8b1, Data2: 0x0844, Data3: 0x4cd6, Data4: [8]byte{0x9d, 0x2d, 0x64, 0x05, 0x37, 0xab, 0x39, 0xe9}}
)

type Reader struct {
	Sites     bool
	ValidHost func(app, host string) bool
}

func (*Reader) Reset() {}

func (r *Reader) Read(ctx context.Context, j native.Job) native.Site {
	profile := j.Program.Site
	if profile == nil || !j.Program.Browser || ctx.Err() != nil || !j.Current(j.Key) {
		return native.Site{}
	}
	defer com.Interruptible(ctx)()
	var uia *com.Object
	hr, _, _ := create.Call(uintptr(unsafe.Pointer(&automation8)), 0, 1, uintptr(unsafe.Pointer(&automation2)), uintptr(unsafe.Pointer(&uia)))
	if int32(hr) < 0 || uia == nil {
		return native.Site{}
	}
	defer uia.Release()
	// IUIAutomation2 inherits 55 IUIAutomation methods after IUnknown.
	if !uia.Call(61, 150) || !uia.Call(63, 150) {
		return native.Site{}
	}
	var root *com.Object
	if !uia.Call(6, j.HWND, uintptr(unsafe.Pointer(&root))) || root == nil {
		return native.Site{}
	}
	defer root.Release()
	var hwnd uintptr
	if !root.Is(20, int32(j.PID)) || !root.Is(21, 50032) || !root.Is(38, 0) ||
		!root.Call(36, uintptr(unsafe.Pointer(&hwnd))) || hwnd != j.HWND {
		return native.Site{}
	}
	walker := uia.Get(16) // RawViewWalker: never flatten through intervening nodes
	if walker == nil {
		return native.Site{}
	}
	defer walker.Release()
	tree := tree{ctx, walker, j}
	return inspect(tree.mode(root, profile), r.Sites && r.ValidHost != nil, func() native.Site {
		return r.document(tree, root, uia, profile)
	})
}

func (r *Reader) document(tree tree, root, uia *com.Object, profile *native.Profile) native.Site {
	result := native.Site{Mode: observe.Ordinary}
	path := append(slices.Clone(profile.Content), native.Step{Type: 50030})
	doc, ok := tree.follow(root, path)
	if !ok || doc == nil {
		return result
	}
	defer doc.Release()
	var pattern *com.Object
	if !doc.Call(14, 10002, uintptr(unsafe.Pointer(&valuePattern)), uintptr(unsafe.Pointer(&pattern))) || pattern == nil {
		return result
	}
	defer pattern.Release()
	if !pattern.Is(5, 1) || !doc.Is(35, 0) || !doc.Is(38, 0) || !tree.live() {
		return result
	}
	domain := readHost(pattern)
	if domain == "" || !r.ValidHost(tree.job.Program.App, domain) || !tree.live() {
		return result
	}
	// Re-resolve the active document. A stale COM element, changed tab,
	// hidden old page, or newly ambiguous browser mode invalidates this read.
	current, ok := tree.follow(root, path)
	if !ok || current == nil {
		return result
	}
	defer current.Release()
	var same int32
	if !uia.Call(3, uintptr(unsafe.Pointer(doc)), uintptr(unsafe.Pointer(current)), uintptr(unsafe.Pointer(&same))) || same == 0 {
		return result
	}
	result.Mode = tree.mode(root, profile)
	if result.Mode == observe.Ordinary && tree.live() {
		result.Domain = domain
	}
	return result
}

func readHost(pattern *com.Object) string {
	var text *uint16
	if !pattern.Call(4, uintptr(unsafe.Pointer(&text))) || text == nil {
		return ""
	}
	defer free.Call(uintptr(unsafe.Pointer(text)))
	n, _, _ := length.Call(uintptr(unsafe.Pointer(text)))
	if n == 0 || n > 65536 {
		return ""
	}
	return host(unsafe.Slice(text, n))
}

type tree struct {
	ctx    context.Context
	walker *com.Object
	job    native.Job
}

func (t tree) live() bool {
	select {
	case <-t.job.Gate.Done:
		return false
	default:
	}
	return t.ctx.Err() == nil && t.job.Current(t.job.Key)
}

func (t tree) mode(root *com.Object, p *native.Profile) observe.Mode {
	if !t.live() {
		return observe.Unverified
	}
	return mode(p, func(steps []native.Step) (bool, bool) {
		element, ok := t.follow(root, steps)
		if element != nil {
			element.Release()
		}
		return element != nil, ok
	})
}

// Positive paths only. Never enumerate descendants, document contents,
// address controls or browser text. ok=false distinguishes provider failure
// and ambiguity from the proven absence of a private-mode marker.
func (t tree) follow(root *com.Object, path []native.Step) (*com.Object, bool) {
	current := root
	for _, step := range path {
		next, ok := t.child(current, step)
		if current != root {
			current.Release()
		}
		if !ok || next == nil {
			return nil, ok
		}
		current = next
	}
	return current, true
}

func (t tree) child(parent *com.Object, step native.Step) (*com.Object, bool) {
	var found, el *com.Object
	if !t.walker.Call(4, uintptr(unsafe.Pointer(parent)), uintptr(unsafe.Pointer(&el))) {
		return nil, false
	}
	for count := 0; el != nil; count++ {
		if count >= 64 || t.ctx.Err() != nil {
			el.Release()
			found.Release()
			return nil, false
		}
		var next *com.Object
		if !t.walker.Call(6, uintptr(unsafe.Pointer(el)), uintptr(unsafe.Pointer(&next))) {
			el.Release()
			found.Release()
			return nil, false
		}
		typ, ok := el.Int(21)
		match := false
		if ok && typ == step.Type {
			match, ok = t.matches(el, step)
		}
		if !ok || match && found != nil {
			el.Release()
			next.Release()
			found.Release()
			return nil, false
		}
		if match {
			found = el
		} else {
			el.Release()
		}
		el = next
	}
	return found, true
}

func (t tree) matches(el *com.Object, s native.Step) (bool, bool) {
	visible, ok := el.Int(38)
	if !ok || visible != 0 {
		return false, ok
	}
	if !el.Is(20, int32(t.job.PID)) {
		return false, false
	}
	if s.Class != "" {
		same, ok := equals(el, 30, s.Class)
		if !ok || !same {
			return false, ok
		}
	}
	if s.ID != "" {
		return equals(el, 29, s.ID)
	}
	return true, true
}

func equals(el *com.Object, slot int, want string) (bool, bool) {
	expected, err := windows.UTF16FromString(want)
	if err != nil || !utf8.ValidString(want) || len(expected) == 0 {
		return false, false
	}
	var text *uint16
	if !el.Call(slot, uintptr(unsafe.Pointer(&text))) {
		return false, false
	}
	if text == nil {
		return false, true
	}
	defer free.Call(uintptr(unsafe.Pointer(text)))
	n, _, _ := length.Call(uintptr(unsafe.Pointer(text)))
	if n > 512 {
		return false, false
	}
	return compareMarker(unsafe.Slice(text, n), expected[:len(expected)-1])
}
