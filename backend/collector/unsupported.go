//go:build !windows || !amd64

package collector

import (
	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/observe"
)

func platform(*activity.Store, map[string]*Program, bool, native.Lookup) (observe.Source, error) {
	return nil, ErrPlatform
}
