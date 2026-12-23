//go:build windows

package zone

import (
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // the IANA database is embedded; Windows has none
	"unsafe"

	"golang.org/x/sys/windows"
)

var procGetDynamicTimeZoneInformation = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetDynamicTimeZoneInformation")

// dynamicTZI is DYNAMIC_TIME_ZONE_INFORMATION.
type dynamicTZI struct {
	Bias                        int32
	StandardName                [32]uint16
	StandardDate                windows.Systemtime
	StandardBias                int32
	DaylightName                [32]uint16
	DaylightDate                windows.Systemtime
	DaylightBias                int32
	TimeZoneKeyName             [128]uint16
	DynamicDaylightTimeDisabled uint8
	_                           [3]byte
}

var errNoMapping = errors.New("zone: windows key not mapped")

// System reads the dynamic time zone and maps its key with the embedded
// CLDR table. With automatic DST adjustment off it uses the fixed standard
// offset. The fingerprint covers key, bias and the DST switch.
func System() (string, *time.Location, error) {
	if err := procGetDynamicTimeZoneInformation.Find(); err != nil {
		return "", nil, err
	}
	var z dynamicTZI
	r, _, _ := procGetDynamicTimeZoneInformation.Call(uintptr(unsafe.Pointer(&z)))
	if r == 0xFFFFFFFF {
		return "", nil, errors.New("zone: query failed")
	}
	key := windows.UTF16ToString(z.TimeZoneKeyName[:])
	fp := fmt.Sprintf("%s|%d|%d|%d|%d|%v|%v", key, z.Bias, z.StandardBias, z.DaylightBias, z.DynamicDaylightTimeDisabled, z.StandardDate, z.DaylightDate)
	if z.DynamicDaylightTimeDisabled != 0 {
		off := -int(z.Bias+z.StandardBias) * 60
		return fp, time.FixedZone(fmt.Sprintf("UTC%+d", off/60), off), nil
	}
	name, ok := windowsZones[key]
	if !ok {
		return fp, nil, errNoMapping
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return fp, nil, err
	}
	return fp, loc, nil
}
