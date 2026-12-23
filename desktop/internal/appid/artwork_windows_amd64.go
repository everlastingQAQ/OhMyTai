package appid

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/png"
	"unsafe"

	"golang.org/x/sys/windows"

	"ohmytai/desktop/internal/winutil"
)

// Called only by a bounded settings worker for a previously admitted app.
// Reopen by process lifetime and rederive identity before reading anything
// for display. Nothing from here participates in the recording decision.
func ReadArtwork(want Identity, loc Locator) (result Artwork) {
	if !want.Valid() || loc.PID == 0 || loc.Born == 0 || !Interactive() {
		return
	}
	ok := withProcess(loc.PID, 0, func(p Process) {
		if p.Locator != loc {
			return
		}
		model, verified := applicationID(windows.Handle(p.Handle))
		if !verified {
			return
		}
		path := p.Image
		if model != "" {
			if Package(model, p.Exe).ID != want.ID {
				return
			}
			var err error
			path, err = windows.UTF16FromString(`shell:AppsFolder\` + model)
			if err != nil {
				return
			}
			defer clear(path)
		} else {
			if !localImage(path) {
				return
			}
			info := readResources(path)
			defer clear(info.data)
			company, product := info.field("CompanyName"), info.field("ProductName")
			if Classic(p.Exe, company, product).ID != want.ID {
				return
			}
			result.Label = displayLabel(info.field("FileDescription"))
			result.Hint = productHint(product, company)
		}
		withShell(func() {
			item := shellItem(path)
			if item == nil {
				return
			}
			defer item.release()
			if model != "" {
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
	})
	if !ok || !Interactive() {
		return Artwork{}
	}
	return
}

var (
	gdi          = windows.NewLazySystemDLL("gdi32.dll")
	getObject    = gdi.NewProc("GetObjectW")
	deleteObject = gdi.NewProc("DeleteObject")
	createDC     = gdi.NewProc("CreateCompatibleDC")
	deleteDC     = gdi.NewProc("DeleteDC")
	getBits      = gdi.NewProc("GetDIBits")
)

const largeIcon = 96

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
	if png.Encode(&buf, img) != nil || buf.Len() > 20<<10 {
		return ""
	}
	return base64.StdEncoding.EncodeToString(buf.Bytes())
}
