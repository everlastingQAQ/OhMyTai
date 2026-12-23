// Command mkres writes the Windows resources of OhMyTai.exe as a COFF
// object (.syso) for the Go linker: the application manifest (asInvoker,
// PerMonitorV2, Common Controls 6, Windows 10+), the icon (logo.go; group ID 1
// is the program's and the tray's, 32512 the window's) and the version
// information. It runs on the build machine only.
//
//	go run ./tools/mkres -o cmd/ohmytai/rsrc_windows_amd64.syso -version 0.1.0 -build <id>
package main

import (
	"flag"
	"fmt"
	"image"
	"log"
	"os"
	"strings"
	"time"

	"github.com/tc-hib/winres"
	"github.com/tc-hib/winres/version"
)

func main() {
	out := flag.String("o", "rsrc_windows_amd64.syso", "output .syso")
	ver := flag.String("version", "0.1.0", "product version (x.y.z)")
	build := flag.String("build", "dev", "build id shown in the version info")
	at := flag.Int64("time", 0, "commit unix timestamp (UTC) for the file version")
	flag.Parse()

	fileVer := *ver
	if *at > 0 {
		parts := strings.Split(*ver, ".")
		if len(parts) < 2 {
			log.Fatalf("invalid version %q", *ver)
		}
		t := time.Unix(*at, 0).UTC()
		epoch := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
		days := max(0, int(t.Sub(epoch)/(24*time.Hour)))
		minute := t.Hour()*60 + t.Minute()
		fileVer = fmt.Sprintf("%s.%s.%d.%d", parts[0], parts[1], days, minute)
	}

	rs := &winres.ResourceSet{}
	var imgs []image.Image
	for _, s := range []int{16, 20, 24, 32, 40, 48, 64, 256} {
		imgs = append(imgs, logo(s))
	}
	icon, err := winres.NewIconFromImages(imgs)
	if err != nil {
		log.Fatal(err)
	}
	if err := rs.SetIcon(winres.ID(1), icon); err != nil {
		log.Fatal(err)
	}
	// Wails gives its window class the icon with the stock number
	// IDI_APPLICATION of the program itself: the same pictures again.
	if err := rs.Set(winres.RT_GROUP_ICON, winres.ID(32512), winres.LCIDNeutral, rs.Get(winres.RT_GROUP_ICON, winres.ID(1), winres.LCIDNeutral)); err != nil {
		log.Fatal(err)
	}
	rs.SetManifest(winres.AppManifest{
		Description:         "OhMyTai",
		Compatibility:       winres.Win10AndAbove,
		ExecutionLevel:      winres.AsInvoker,
		DPIAwareness:        winres.DPIPerMonitorV2,
		UseCommonControlsV6: true,
	})
	vi := version.Info{}
	vi.SetFileVersion(fileVer)
	vi.SetProductVersion(*ver)
	for k, v := range map[string]string{
		version.ProductName:      "OhMyTai",
		version.FileDescription:  "OhMyTai",
		version.OriginalFilename: "OhMyTai.exe",
		version.InternalName:     "OhMyTai",
		version.Comments:         "build " + *build,
	} {
		if err := vi.Set(version.LangDefault, k, v); err != nil {
			log.Fatal(err)
		}
	}
	rs.SetVersionInfo(vi)
	f, err := os.Create(*out)
	if err != nil {
		log.Fatal(err)
	}
	if err := rs.WriteObject(f, winres.ArchAMD64); err != nil {
		log.Fatal(err)
	}
	if err := f.Close(); err != nil {
		log.Fatal(err)
	}
}
