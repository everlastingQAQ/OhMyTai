// Package instance holds the per-session election mutex, the ui mutex used
// for orphan adoption, and the cross-session library lock instance.lock
// (opened with share mode 0, kept until exit; 01-design §6.8).
package instance

import "errors"

// ErrLocked means another session holds instance.lock.
var ErrLocked = errors.New("instance: library locked")

// BgName, UIName and SetupName are the Local\ (per-session) mutex names.
func BgName(sid string) string    { return `Local\OhMyTai-` + sid + `-bg` }
func UIName(sid string) string    { return `Local\OhMyTai-` + sid + `-ui` }
func SetupName(sid string) string { return `Local\OhMyTai-` + sid + `-setup` }
