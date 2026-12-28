package lang

import (
	"encoding/json"
	"testing"
)

// Any Chinese Windows display language gives Chinese, everything else English.
func TestResolveFollowsTheSystem(t *testing.T) {
	for _, tag := range []string{"zh-CN", "zh-TW", "zh-HK", "zh-SG", "zh-Hans-CN", "zh", "ZH-cn", ""} {
		if got := Resolve(System, tag); got != ZH {
			t.Errorf("%q: %v", tag, got)
		}
	}
	for _, tag := range []string{"en-US", "en-GB", "ja-JP", "ko-KR", "de-DE", "fr-FR", "za-CN", "zha-CN"} {
		if got := Resolve(System, tag); got != EN {
			t.Errorf("%q: %v", tag, got)
		}
	}
	// A choice stands whatever Windows shows itself in.
	if Resolve(Chinese, "en-US") != ZH || Resolve(English, "zh-CN") != EN {
		t.Error("a choice was not kept to")
	}
}

func TestStateInJSON(t *testing.T) {
	b, err := json.Marshal(State{System, EN})
	if err != nil || string(b) != `{"choice":"system","language":"en"}` {
		t.Fatal(string(b), err)
	}
	var back State
	if err := json.Unmarshal(b, &back); err != nil || back != (State{System, EN}) {
		t.Fatal(back, err)
	}
	if err := json.Unmarshal([]byte(`{"language":"fr"}`), &back); err == nil {
		t.Fatal("an unknown language was read")
	}
}

func TestText(t *testing.T) {
	x := T("第 %d 个", "number %d")
	if x.In(ZH) != "第 %d 个" || x.Format(EN, 2) != "number 2" {
		t.Fatal(x.In(ZH), x.Format(EN, 2))
	}
}
