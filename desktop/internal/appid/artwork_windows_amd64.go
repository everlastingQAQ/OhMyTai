package appid

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"image"
	"image/png"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"ohmytai/desktop/internal/winutil"
)

const (
	largeIcon            = 96
	appsFolderScanBudget = 950 * time.Millisecond
	appPathsScanBudget   = 250 * time.Millisecond
	maxFallbackPIDs      = 64
	maxPathsPerExe       = 8
	maxIndexedExes       = 1024
	maxIndexedPackages   = 1024
)

// installedIndex caches AppsFolder and App Paths metadata for the lifetime of
// a single short-lived --icon-helper subprocess. Paths and AUMIDs never leave
// the helper process and are cleared when the helper exits.
type installedIndex struct {
	loaded     bool
	pkgModels  map[string]string
	filesByExe map[string][]string
}

func (idx *installedIndex) clear() {
	if idx == nil {
		return
	}
	clear(idx.pkgModels)
	for k, v := range idx.filesByExe {
		clear(v)
		delete(idx.filesByExe, k)
	}
	idx.pkgModels = nil
	idx.filesByExe = nil
	idx.loaded = false
}

func (idx *installedIndex) addFile(path string) {
	if path == "" {
		return
	}
	exeKey := Canonical(filepath.Base(path))
	if exeKey == "" {
		return
	}
	if idx.filesByExe == nil {
		idx.filesByExe = make(map[string][]string)
	}
	list := idx.filesByExe[exeKey]
	if len(list) == 0 && len(idx.filesByExe) >= maxIndexedExes {
		return
	}
	if len(list) >= maxPathsPerExe {
		return
	}
	for _, existing := range list {
		if strings.EqualFold(existing, path) {
			return
		}
	}
	idx.filesByExe[exeKey] = append(list, path)
}

func (idx *installedIndex) load() {
	if idx == nil || idx.loaded {
		return
	}
	if idx.pkgModels == nil {
		idx.pkgModels = make(map[string]string)
	}
	if idx.filesByExe == nil {
		idx.filesByExe = make(map[string][]string)
	}
	appsComplete := false
	withShell(func() { appsComplete = idx.scanAppsFolder(time.Now().Add(appsFolderScanBudget)) })
	pathsComplete := idx.scanAppPaths(time.Now().Add(appPathsScanBudget))
	if appsComplete && pathsComplete {
		idx.loaded = true
	}
}

func (idx *installedIndex) scanAppsFolder(deadline time.Time) bool {
	var folder, items *object
	hr, _, _ := knownFolder.Call(uintptr(unsafe.Pointer(windows.FOLDERID_AppsFolder)), 0, 0,
		uintptr(unsafe.Pointer(&itemID)), uintptr(unsafe.Pointer(&folder)))
	if int32(hr) < 0 || folder == nil {
		return false
	}
	defer folder.release()
	// IShellItem::BindToHandler(BHID_EnumItems, IEnumShellItems)
	if !folder.call(3, 0, uintptr(unsafe.Pointer(&enumHandler)), uintptr(unsafe.Pointer(&enumID)), uintptr(unsafe.Pointer(&items))) || items == nil {
		return false
	}
	defer items.release()
	for n := 0; n < 1024; n++ {
		if time.Now().After(deadline) {
			return false
		}
		if n&15 == 0 && !Interactive() {
			return false
		}
		winutil.Drain()
		var item *object
		var fetched uint32
		if !items.call(3, 1, uintptr(unsafe.Pointer(&item)), uintptr(unsafe.Pointer(&fetched))) || item == nil {
			return true
		}
		properties := item.query(&item2ID)
		if properties != nil {
			model := properties.property(&modelKey)
			if family, app, ok := strings.Cut(model, "!"); ok && family != "" && app != "" {
				if pid := Package(model, "").ID; pid != "" && idx.pkgModels[pid] == "" && len(idx.pkgModels) < maxIndexedPackages {
					idx.pkgModels[pid] = model
				}
			} else {
				target := normalizeExePath(properties.property(&linkKey))
				if target == "" {
					target = normalizeExePath(model)
				}
				idx.addFile(target)
			}
			properties.release()
		}
		item.release()
	}
	return true
}

func (idx *installedIndex) scanAppPaths(deadline time.Time) bool {
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, bits := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			if time.Now().After(deadline) || !Interactive() {
				return false
			}
			k, err := registry.OpenKey(root, `Software\Microsoft\Windows\CurrentVersion\App Paths`, registry.ENUMERATE_SUB_KEYS|bits)
			if err != nil {
				continue
			}
			names, _ := k.ReadSubKeyNames(512)
			for i, exe := range names {
				if time.Now().After(deadline) || (i&15 == 0 && !Interactive()) {
					k.Close()
					return false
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
				if err == nil {
					idx.addFile(normalizeExePath(value))
				}
			}
			k.Close()
		}
	}
	return true
}

func hasLocalDrivePrefix(p string) bool {
	if len(p) < 4 || p[1] != ':' || p[2] != '\\' {
		return false
	}
	c := p[0]
	return (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
}

func normalizeExePath(raw string) string {
	p := strings.Trim(strings.TrimSpace(raw), `"`)
	if !hasLocalDrivePrefix(p) || !filepath.IsAbs(p) {
		return ""
	}
	exe := filepath.Base(p)
	if !ValidExe(exe) || SharedHost(exe) {
		return ""
	}
	return p
}

func lookupAppPathByExe(exe string) []string {
	if !ValidExe(exe) || SharedHost(exe) {
		return nil
	}
	subPath := `Software\Microsoft\Windows\CurrentVersion\App Paths\` + exe
	var out []string
	for _, root := range []registry.Key{registry.CURRENT_USER, registry.LOCAL_MACHINE} {
		for _, bits := range []uint32{registry.WOW64_64KEY, registry.WOW64_32KEY} {
			k, err := registry.OpenKey(root, subPath, registry.QUERY_VALUE|bits)
			if err != nil {
				continue
			}
			value, _, err := k.GetStringValue("")
			k.Close()
			if err != nil {
				continue
			}
			target := normalizeExePath(value)
			if target == "" {
				continue
			}
			dup := false
			for _, existing := range out {
				if strings.EqualFold(existing, target) {
					dup = true
					break
				}
			}
			if !dup {
				out = append(out, target)
			}
		}
	}
	return out
}

func matchingProcessPIDs(exe string, limit int) []uint32 {
	if !ValidExe(exe) || limit <= 0 {
		return nil
	}
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(snap)
	var pe windows.ProcessEntry32
	pe.Size = uint32(unsafe.Sizeof(pe))
	if err := windows.Process32First(snap, &pe); err != nil {
		return nil
	}
	selfPID := windows.GetCurrentProcessId()
	var pids []uint32
	for {
		if pe.ProcessID != 0 && pe.ProcessID != selfPID && strings.EqualFold(windows.UTF16ToString(pe.ExeFile[:]), exe) {
			pids = append(pids, pe.ProcessID)
			if len(pids) >= limit {
				break
			}
		}
		if err := windows.Process32Next(snap, &pe); err != nil {
			break
		}
	}
	return pids
}

func targetHash(prefix, target string) [32]byte {
	return sha256.Sum256([]byte(prefix + strings.ToLower(target)))
}

func newSessionArtworkReader() (Reader, func()) {
	idx := &installedIndex{}
	return func(want Identity, loc Locator) Artwork {
		return readArtwork(want, loc, idx)
	}, idx.clear
}

// Called only by a bounded helper/settings worker for a previously admitted app.
// Reopen by process lifetime and rederive identity before reading anything
// for display. When loc is zero, fall back to matching running processes by EXE
// and then installed AppsFolder / App Paths entries while strictly verifying
// want.ID. Nothing from here participates in the recording decision.
func ReadArtwork(want Identity, loc Locator) Artwork {
	return readArtwork(want, loc, nil)
}

func readArtwork(want Identity, loc Locator, idx *installedIndex) Artwork {
	if !want.Valid() || !Interactive() {
		return Artwork{}
	}
	if loc.PID == 0 && loc.Born == 0 {
		if want.ID[0] != 'p' && SharedHost(want.Exe) {
			return Artwork{}
		}
		return readArtworkFallback(want, idx)
	}
	if loc.PID == 0 || loc.Born == 0 {
		return Artwork{}
	}
	return readArtworkFromProcess(want, loc, true, nil)
}

func readArtworkFromProcess(want Identity, loc Locator, requireLoc bool, tried map[[32]byte]bool) (result Artwork) {
	ok := withProcess(loc.PID, 0, func(p Process) {
		if requireLoc && p.Locator != loc {
			return
		}
		model, verified := applicationID(windows.Handle(p.Handle))
		if !verified {
			return
		}
		if model != "" {
			if Package(model, p.Exe).ID != want.ID {
				return
			}
			if tried != nil {
				key := targetHash("p:", model)
				if tried[key] {
					return
				}
				tried[key] = true
			}
			path, err := windows.UTF16FromString(`shell:AppsFolder\` + model)
			if err != nil {
				return
			}
			defer clear(path)
			result = extractShellArtwork(path, true)
			if result.PNG == "" && localImage(p.Image) {
				result.PNG = extractClassicIcon(p.Image)
			}
			return
		}
		if want.ID[0] == 'p' || SharedHost(p.Exe) || !localImage(p.Image) {
			return
		}
		if tried != nil {
			key := targetHash("f:", windows.UTF16ToString(p.Image))
			if tried[key] {
				return
			}
			tried[key] = true
		}
		info := readResources(p.Image)
		defer clear(info.data)
		company, product := info.field("CompanyName"), info.field("ProductName")
		if Classic(p.Exe, company, product).ID != want.ID {
			return
		}
		result.Label = displayLabel(info.field("FileDescription"))
		result.Hint = productHint(product, company)
		result.PNG = extractClassicIcon(p.Image)
	})
	if !ok || !Interactive() {
		return Artwork{}
	}
	return result
}

func readArtworkFromFile(want Identity, path string) Artwork {
	exe := filepath.Base(path)
	if !ValidExe(exe) || !filepath.IsAbs(path) || SharedHost(exe) || !strings.EqualFold(exe, want.Exe) {
		return Artwork{}
	}
	u, err := windows.UTF16FromString(path)
	if err != nil {
		return Artwork{}
	}
	defer clear(u)
	if !localImage(u) {
		return Artwork{}
	}
	attr, err := windows.GetFileAttributes(&u[0])
	if err != nil || attr&windows.FILE_ATTRIBUTE_DIRECTORY != 0 {
		return Artwork{}
	}
	info := readResources(u)
	defer clear(info.data)
	company, product := info.field("CompanyName"), info.field("ProductName")
	if Classic(exe, company, product).ID != want.ID {
		return Artwork{}
	}
	var result Artwork
	result.Label = displayLabel(info.field("FileDescription"))
	result.Hint = productHint(product, company)
	result.PNG = extractClassicIcon(u)
	if !Interactive() {
		return Artwork{}
	}
	return result
}

func readArtworkFallback(want Identity, idx *installedIndex) Artwork {
	tried := make(map[[32]byte]bool)
	var best Artwork

	// Priority 1: running processes matching want.Exe (including tray/background
	// processes with no visible main window).
	if want.Exe != "" {
		for _, pid := range matchingProcessPIDs(want.Exe, maxFallbackPIDs) {
			if !Interactive() {
				return Artwork{}
			}
			art := readArtworkFromProcess(want, Locator{PID: pid}, false, tried)
			if art.PNG != "" {
				return art
			}
			if best == (Artwork{}) && art != (Artwork{}) {
				best = art
			}
		}
	}

	// Priority 2a: direct App Paths registry match for classic executables.
	if want.ID[0] != 'p' && want.Exe != "" {
		for _, p := range lookupAppPathByExe(want.Exe) {
			if !Interactive() {
				return Artwork{}
			}
			key := targetHash("f:", p)
			if tried[key] {
				continue
			}
			tried[key] = true
			art := readArtworkFromFile(want, p)
			if art.PNG != "" {
				return art
			}
			if best == (Artwork{}) && art != (Artwork{}) {
				best = art
			}
		}
	}

	// Priority 2b: installed AppsFolder & App Paths index cached for this
	// short-lived helper process.
	if !Interactive() {
		return Artwork{}
	}
	if idx == nil {
		idx = &installedIndex{}
		defer idx.clear()
	}
	if !idx.loaded {
		idx.load()
	}
	if !Interactive() {
		return Artwork{}
	}
	if want.ID[0] == 'p' {
		if model := idx.pkgModels[want.ID]; model != "" && Package(model, "").ID == want.ID {
			key := targetHash("p:", model)
			if !tried[key] {
				tried[key] = true
				if shellPath, err := windows.UTF16FromString(`shell:AppsFolder\` + model); err == nil {
					art := extractShellArtwork(shellPath, true)
					clear(shellPath)
					if !Interactive() {
						return Artwork{}
					}
					if art.PNG != "" {
						return art
					}
					if best == (Artwork{}) && art != (Artwork{}) {
						best = art
					}
				}
			}
		}
	} else if want.Exe != "" {
		for _, p := range idx.filesByExe[Canonical(want.Exe)] {
			if !Interactive() {
				return Artwork{}
			}
			key := targetHash("f:", p)
			if tried[key] {
				continue
			}
			tried[key] = true
			art := readArtworkFromFile(want, p)
			if art.PNG != "" {
				return art
			}
			if best == (Artwork{}) && art != (Artwork{}) {
				best = art
			}
		}
	}
	if !Interactive() {
		return Artwork{}
	}
	return best
}

func extractShellArtwork(path []uint16, wantLabel bool) (result Artwork) {
	withShell(func() {
		item := shellItem(path)
		if item == nil {
			return
		}
		defer item.release()
		if wantLabel {
			result.Label = item.displayName()
		}
		factory := item.query(&imageID)
		if factory == nil {
			return
		}
		defer factory.release()
		// The timeline shows the icon about 70 px high. 48 is the shell's
		// own "extra large" size, for programs without a usable larger icon.
		for _, size := range [...]uintptr{largeIcon, 48} {
			winutil.Drain()
			// IShellItemImageFactory::GetImage(SIZE{size,size}, SIIGBF_ICONONLY).
			// On amd64 the two LONGs in SIZE are passed in one register.
			var bitmap uintptr
			if factory.call(3, size|size<<32, 4, uintptr(unsafe.Pointer(&bitmap))) && bitmap != 0 {
				result.PNG = encodeIcon(bitmap, size == largeIcon)
				deleteObject.Call(bitmap)
			}
			if result.PNG != "" {
				return
			}
		}
	})
	return result
}

func extractClassicIcon(path []uint16) string {
	if pngData := extractShellArtwork(path, false).PNG; pngData != "" {
		return pngData
	}
	return extractIconExFallback(path)
}

var (
	gdi              = windows.NewLazySystemDLL("gdi32.dll")
	getObject        = gdi.NewProc("GetObjectW")
	deleteObject     = gdi.NewProc("DeleteObject")
	createDC         = gdi.NewProc("CreateCompatibleDC")
	deleteDC         = gdi.NewProc("DeleteDC")
	getBits          = gdi.NewProc("GetDIBits")
	createDIBSection = gdi.NewProc("CreateDIBSection")
	selectObject     = gdi.NewProc("SelectObject")

	extractIconEx = shell.NewProc("ExtractIconExW")
	destroyIcon   = user.NewProc("DestroyIcon")
	getIconInfo   = user.NewProc("GetIconInfo")
	drawIconEx    = user.NewProc("DrawIconEx")
)

func extractIconExFallback(path []uint16) string {
	if len(path) == 0 {
		return ""
	}
	var hicon uintptr
	n, _, _ := extractIconEx.Call(uintptr(unsafe.Pointer(&path[0])), 0, uintptr(unsafe.Pointer(&hicon)), 0, 1)
	if uint32(n) == 0 || uint32(n) == ^uint32(0) || hicon == 0 {
		return ""
	}
	defer destroyIcon.Call(hicon)

	w, h := int32(48), int32(48)
	var ii struct {
		fIcon    int32
		xHotspot uint32
		yHotspot uint32
		hbmMask  uintptr
		hbmColor uintptr
	}
	if ok, _, _ := getIconInfo.Call(hicon, uintptr(unsafe.Pointer(&ii))); ok != 0 {
		if ii.hbmMask != 0 {
			defer deleteObject.Call(ii.hbmMask)
		}
		if ii.hbmColor != 0 {
			defer deleteObject.Call(ii.hbmColor)
			var bm struct {
				Type, Width, Height, Stride int32
				Planes, Bits                uint16
				Data                        uintptr
			}
			if got, _, _ := getObject.Call(ii.hbmColor, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm))); got != 0 {
				if bm.Width >= 16 && bm.Width <= largeIcon && bm.Height >= 16 && bm.Height <= largeIcon {
					w, h = bm.Width, bm.Height
				}
			}
		}
	}

	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		return ""
	}
	defer deleteDC.Call(dc)

	info := struct {
		Size          uint32
		Width, Height int32
		Planes, Bits  uint16
		Fields        [6]uint32
	}{Size: 40, Width: w, Height: -h, Planes: 1, Bits: 32}

	var bits unsafe.Pointer
	dib, _, _ := createDIBSection.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if dib == 0 || bits == nil {
		return ""
	}
	defer deleteObject.Call(dib)

	old, _, _ := selectObject.Call(dc, dib)
	if old == 0 {
		return ""
	}
	defer selectObject.Call(dc, old)

	pix := unsafe.Slice((*byte)(bits), int(w)*int(h)*4)
	clear(pix)
	const diNormal = 3
	if ok, _, _ := drawIconEx.Call(dc, 0, 0, hicon, uintptr(w), uintptr(h), 0, 0, diNormal); ok == 0 {
		return ""
	}
	black := bytes.Clone(pix)
	hasAlpha := false
	for i := 3; i < len(black); i += 4 {
		if black[i] != 0 {
			hasAlpha = true
			break
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, int(w), int(h)))
	if hasAlpha {
		for i := 0; i < len(black); i += 4 {
			img.Pix[i] = black[i+2]
			img.Pix[i+1] = black[i+1]
			img.Pix[i+2] = black[i]
			img.Pix[i+3] = black[i+3]
		}
	} else {
		for i := 0; i < len(pix); i += 4 {
			pix[i], pix[i+1], pix[i+2], pix[i+3] = 255, 255, 255, 0
		}
		if ok, _, _ := drawIconEx.Call(dc, 0, 0, hicon, uintptr(w), uintptr(h), 0, 0, diNormal); ok == 0 {
			return ""
		}
		for i := 0; i < len(pix); i += 4 {
			if black[i] == 0 && black[i+1] == 0 && black[i+2] == 0 && pix[i] == 255 && pix[i+1] == 255 && pix[i+2] == 255 {
				continue
			}
			img.Pix[i] = black[i+2]
			img.Pix[i+1] = black[i+1]
			img.Pix[i+2] = black[i]
			img.Pix[i+3] = 255
		}
	}
	if !filled(img) {
		return ""
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil || buf.Len() > MaxIconBytes {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}

// Read the shell-provided icon bitmap using a memory DC. No capture DC,
// desktop image, window pixels, document thumbnail or filesystem cache.
// strict refuses a canvas that is mostly empty or has no transparency.
func encodeIcon(bitmap uintptr, strict bool) string {
	var bm struct {
		Type, Width, Height, Stride int32
		Planes, Bits                uint16
		Data                        uintptr
	}
	n, _, _ := getObject.Call(bitmap, unsafe.Sizeof(bm), uintptr(unsafe.Pointer(&bm)))
	if n == 0 || bm.Width < 1 || bm.Height < 1 || bm.Width > largeIcon || bm.Height > largeIcon {
		return ""
	}
	dc, _, _ := createDC.Call(0)
	if dc == 0 {
		return ""
	}
	defer deleteDC.Call(dc)
	info := struct {
		Size          uint32
		Width, Height int32
		Planes, Bits  uint16
		Fields        [6]uint32
	}{Size: 40, Width: bm.Width, Height: -bm.Height, Planes: 1, Bits: 32}
	img := image.NewRGBA(image.Rect(0, 0, int(bm.Width), int(bm.Height)))
	n, _, _ = getBits.Call(dc, bitmap, 0, uintptr(bm.Height), uintptr(unsafe.Pointer(&img.Pix[0])), uintptr(unsafe.Pointer(&info)), 0)
	if int32(n) != bm.Height {
		return ""
	}
	alpha := false
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i], img.Pix[i+2] = img.Pix[i+2], img.Pix[i]
		alpha = alpha || img.Pix[i+3] != 0
	}
	if strict && (!alpha || !filled(img)) {
		return ""
	}
	if !alpha {
		for i := 3; i < len(img.Pix); i += 4 {
			img.Pix[i] = 255
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, img) != nil || buf.Len() > MaxIconBytes {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}
