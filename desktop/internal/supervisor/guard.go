package supervisor

import (
	"context"
	"errors"

	"ohmytai/backend/activity"
)

// errUnfinished: a replacement of the data was cut short and cannot be
// finished now. Its files may be a mix, so nothing may read them.
var errUnfinished = errors.New("supervisor: replacement of the data is unfinished")

// guarded is d with every way to the live database behind Resume. New applies
// it, so that no open, wherever it is called from, can meet a mix of old and
// new files: the replacement is finished first, or the open is refused.
func guarded(d Deps) Deps {
	finish, open, recovering := d.Resume, d.Open, d.Recover
	if finish == nil {
		return d
	}
	d.Open = func(path string, rules activity.Rules) (*activity.Store, error) {
		if finish() != nil {
			return nil, errUnfinished
		}
		return open(path, rules)
	}
	if recovering != nil {
		d.Recover = func(ctx context.Context) (bool, error) {
			if finish() != nil {
				return false, errUnfinished
			}
			recovered, err := recovering(ctx)
			// A recovery that failed may have left its own swap behind.
			if err != nil && finish() != nil {
				err = errUnfinished
			}
			return recovered, err
		}
	}
	return d
}
