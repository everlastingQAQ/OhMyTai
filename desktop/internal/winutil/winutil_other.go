//go:build !windows

package winutil

import (
	"errors"
	"os"
	"strconv"
)

var errPlatform = errors.New("winutil: Windows only")

func UserSID() (string, error)                    { return "S-1-5-21-0-0-0-" + strconv.Itoa(os.Getuid()), nil }
func LogonSID() (string, error)                   { return "S-1-5-5-0-0", nil }
func SessionID() (uint32, error)                  { return 1, nil }
func UILanguage() string                          { return "zh-CN" }
func ProcessSession(uint32) (uint32, error)       { return 1, nil }
func ImagePath() (string, error)                  { return os.Executable() }
func ProcessImage(uint32) (string, error)         { return "", errPlatform }
func Elevated() bool                              { return false }
func MessageBox(title, text string, _ uint32) int { return IDOK }
func AllowForeground(uint32)                      {}
func OpenURL(string) bool                         { return false }
func OpenDir(string) bool                         { return false }
func Pump(work func())                            { work() }
func Drain()                                      {}
func Windows(uint32) string                       { return "" }
func ReadAutostart() (string, bool, bool, error)  { return "", false, false, nil }
func WriteAutostart(string) error                 { return errPlatform }
func DeleteAutostart() error                      { return errPlatform }
