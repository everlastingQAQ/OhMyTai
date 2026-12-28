package hostapi

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"ohmytai/desktop/internal/ipc"
	"ohmytai/desktop/internal/lang"
	"ohmytai/desktop/internal/supervisor"
)

type chosen struct {
	choices []lang.Choice
	fail    bool
}

func (c *chosen) Choose(x lang.Choice) (lang.State, error) {
	if c.fail {
		return lang.State{}, errors.New("synthetic")
	}
	c.choices = append(c.choices, x)
	return lang.State{Choice: x, Language: lang.Resolve(x, "en-US")}, nil
}

func TestLanguageSet(t *testing.T) {
	h := start(t, false, time.UTC)
	h.waitPhase(supervisor.ConsentNeeded)
	page := h.dial(ipc.RoleUI)
	call := func(p any) (json.RawMessage, *ipc.Error) {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		return page.Call(ctx, "language.set", p)
	}
	if _, e := call(map[string]string{"choice": "en"}); e == nil || e.Code != ipc.CodeIncompatible {
		t.Fatal("without anything that keeps it:", e)
	}
	words := &chosen{}
	h.api.Language = words
	for _, bad := range []any{nil, map[string]string{}, map[string]string{"choice": "fr"}, map[string]any{"choice": "en", "more": 1}} {
		if _, e := call(bad); e == nil || e.Code != ipc.CodeBadRequest {
			t.Fatal(bad, e)
		}
	}
	r, e := call(map[string]string{"choice": "system"})
	if e != nil || string(r) != `{"choice":"system","language":"en"}` || len(words.choices) != 1 {
		t.Fatal(string(r), e, words.choices)
	}
	words.fail = true
	if _, e := call(map[string]string{"choice": "zh"}); e == nil || e.Code != ipc.CodeStorage {
		t.Fatal(e)
	}
}
