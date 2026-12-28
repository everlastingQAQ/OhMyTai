package appid

import (
	"cmp"
	"context"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/winutil"
)

func PickFile(path string, l lang.Lang) *Choice {
	path = strings.Trim(strings.TrimSpace(path), `"`)
	exe := filepath.Base(path)
	if !ValidExe(exe) || !filepath.IsAbs(path) || SharedHost(exe) {
		return nil
	}
	u, err := windows.UTF16FromString(path)
	if err != nil {
		return nil
	}
	defer clear(u)
	if !localImage(u) {
		return nil
	}
	if attr, err := windows.GetFileAttributes(&u[0]); err != nil || attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return nil
	}
	var hint string
	id := fileIdentity(u, exe, &hint)
	return localChoice(id, hint, l)
}

func localChoice(id Identity, hint string, l lang.Lang) *Choice {
	choice := SuggestChoice(id, "", l)
	if choice != nil {
		choice.Hint = hint
	}
	return choice
}

// Both lists are requested explicitly from the exception picker. Nothing
// enumerated is reported to the recorder or cached as activity.
func Choices(ctx context.Context, source string, l lang.Lang) []Choice {
	out := make([]Choice, 0)
	seen := map[string]bool{}
	add := func(v *Choice) {
		if v == nil || seen[v.ID] || len(out) >= 1024 {
			return
		}
		out = append(out, *v)
		seen[v.ID] = true
	}
	switch source {
	case "running":
		list := new(windowList)
		// Proc.Call keeps list on the heap. A callback can move the stack.
		allWindows.Call(windowProc, uintptr(unsafe.Pointer(list)))
		for _, w := range list.values[:list.n] {
			if ctx.Err() != nil {
				break
			}
			pid := windowPID(w)
			if pid == 0 || pid == windows.GetCurrentProcessId() {
				continue
			}
			var result *Choice
			if withProcess(pid, w, func(p Process) {
				var hint string
				id, _ := inspect(p, &hint)
				result = localChoice(id, hint, l)
			}) {
				add(result)
			}
		}
	case "system":
		withShell(func() { enumerateApps(ctx, l, add) })
		for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
			for _, bits := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
				if ctx.Err() != nil {
					break
				}
				appPaths(ctx, root, bits, l, add)
			}
		}
	}
	slices.SortFunc(out, func(a, b Choice) int {
		return cmp.Or(strings.Compare(Canonical(a.Name), Canonical(b.Name)), strings.Compare(a.ID, b.ID))
	})
	return out
}

func appPaths(ctx context.Context, root registry.Key, bits uint32, l lang.Lang, add func(*Choice)) {
	k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\App Paths`, registry.ENUMERATE_SUB_KEYS|bits)
	if err != nil {
		return
	}
	defer k.Close()
	names, _ := k.ReadSubKeyNames(512)
	for _, exe := range names {
		if ctx.Err() != nil {
			return
		}
		if !ValidExe(exe) {
			continue
		}
		sub, err := registry.OpenKey(k, exe, registry.QUERY_VALUE|bits)
		if err != nil {
			continue
		}
		value, _, err := sub.GetStringValue("")
		sub.Close()
		// Do not expand environment variables or parse command lines.
		if err == nil {
			add(PickFile(value, l))
		}
	}
}

func enumerateApps(ctx context.Context, l lang.Lang, add func(*Choice)) {
	var folder, items *object
	hr, _, _ := knownFolder.Call(uintptr(unsafe.Pointer(windows.FOLDERID_AppsFolder)), 0, 0,
		uintptr(unsafe.Pointer(&itemID)), uintptr(unsafe.Pointer(&folder)))
	if int32(hr) < 0 || folder == nil {
		return
	}
	defer folder.release()
	// IShellItem::BindToHandler(BHID_EnumItems, IEnumShellItems)
	if !folder.call(3, 0, uintptr(unsafe.Pointer(&enumHandler)), uintptr(unsafe.Pointer(&enumID)), uintptr(unsafe.Pointer(&items))) || items == nil {
		return
	}
	defer items.release()
	for n := 0; n < 1024 && ctx.Err() == nil; n++ {
		winutil.Drain()
		var item *object
		var fetched uint32
		if !items.call(3, 1, uintptr(unsafe.Pointer(&item)), uintptr(unsafe.Pointer(&fetched))) || item == nil {
			return
		}
		add(itemChoice(item, l))
		item.release()
	}
}

func itemChoice(item *object, l lang.Lang) *Choice {
	properties := item.query(&item2ID)
	if properties == nil {
		return nil
	}
	defer properties.release()
	id := properties.property(&modelKey)
	if family, app, ok := strings.Cut(id, "!"); ok && family != "" && app != "" {
		return SuggestChoice(Package(id, ""), item.displayName(), l)
	}
	// Shortcut targets are reduced with the same file identity as the
	// manual picker. Ignore non-executable or unresolved entries.
	return PickFile(properties.property(&linkKey), l)
}
