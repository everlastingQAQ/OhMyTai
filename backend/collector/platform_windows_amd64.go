package collector

import (
	"context"

	"ohmytai/backend/activity"
	"ohmytai/backend/collector/internal/com"
	"ohmytai/backend/collector/internal/desktop"
	"ohmytai/backend/collector/internal/media"
	"ohmytai/backend/collector/internal/native"
	"ohmytai/backend/collector/internal/playback"
	"ohmytai/backend/collector/internal/probe"
	"ohmytai/backend/collector/internal/site"
	"ohmytai/backend/collector/observe"
)

type windowsSource struct {
	programs map[string]*Program
	lookup   native.Lookup
	pipeline probe.Pipeline
}

func platform(store *activity.Store, programs map[string]*Program, sites bool, lookup native.Lookup, website Website) (observe.Source, error) {
	pipeline := probe.Pipeline{
		Check: func(app, domain string) probe.Decision {
			policy, restricted, err := store.ForegroundPolicy(app, domain)
			return probe.Decision{Invalid: err != nil, Excluded: policy == activity.Exclude, Restricted: restricted, InputOnly: policy == activity.InputOnly}
		},
		Init: func() func() {
			if !com.Initialize() {
				return nil
			}
			return com.Finish
		},
		Media: &media.Reader{},
		Sites: &site.Reader{Sites: sites, ValidHost: func(app, host string) bool {
			_, _, err := store.ForegroundPolicy(app, host)
			return err == nil
		}},
		Website:    website,
		Current:    desktop.Current,
		Fullscreen: desktop.Fullscreen,
	}
	return &windowsSource{lookup: lookup, programs: programs, pipeline: assemble(pipeline, lookup, playback.System())}, nil
}

func (s *windowsSource) Run(ctx context.Context, sink observe.Sink) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	frames := make(chan native.Frame, 4)
	finished := make(chan error, 1)
	go func() {
		err := desktop.Run(ctx, s.programs, s.lookup, sink, media.Changed, frames)
		close(frames)
		finished <- err
	}()
	s.pipeline.Run(ctx, frames, sink)
	cancel()
	return <-finished
}
