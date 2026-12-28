package browserwire_test

import (
	"bytes"
	"encoding/base64"
	"io"
	"slices"
	"strings"
	"testing"

	"ohmytai/desktop/internal/browserwire"
)

// Only an icon may be longer than a site's name, and only so long.
func TestAnIconAndItsBounds(t *testing.T) {
	longest := strings.Repeat(strings.Repeat("a", 63)+".", 3) + strings.Repeat("a", 61)
	icon := browserwire.Icon{Ver: "1.1.0", Of: longest, PNG: bytes.Repeat([]byte{7}, browserwire.MaxIcon)}
	var buf bytes.Buffer
	if err := browserwire.Write(&buf, icon); err != nil {
		t.Fatal(err)
	}
	sent := slices.Clone(buf.Bytes())
	body, err := browserwire.ReadUp(&buf)
	if err != nil || len(body) > browserwire.MaxIconMessage {
		t.Fatal(err, len(body))
	}
	if got, err := browserwire.ParseIcon(body); err != nil || got.Of != icon.Of || !bytes.Equal(got.PNG, icon.PNG) {
		t.Fatal(err)
	}
	if _, err := browserwire.ParseUp(body); err == nil {
		t.Fatal("an icon read as a site")
	}
	// What OhMyTai says to a helper stays as short as it was.
	if _, err := browserwire.Read(bytes.NewReader(sent)); err == nil {
		t.Fatal("too long for that way")
	}
	if _, err := browserwire.ReadUp(bytes.NewReader(frame(strings.Repeat("x", browserwire.MaxIconMessage+1)))); err == nil {
		t.Fatal("too long")
	}
	if browserwire.Write(io.Discard, browserwire.Up{Ver: "1", Host: strings.Repeat("a", browserwire.MaxMessage)}) == nil {
		t.Fatal("a long site was written")
	}
	png := base64.StdEncoding.EncodeToString([]byte("p"))
	big := base64.StdEncoding.EncodeToString(make([]byte, browserwire.MaxIcon+1))
	for _, s := range []string{
		`{"ver":"1.0.0","of":"a.example","png":""}`,
		`{"ver":"1.0.0","of":"a.example"}`,
		`{"ver":"1.0.0","of":"a.example","png":"` + big + `"}`,
		`{"ver":"1.0.0","of":"a.example","png":"not base64!"}`,
		`{"ver":"1.0.0","of":"a.example/secret","png":"` + png + `"}`,
		`{"ver":"1.0.0","of":"localhost","png":"` + png + `"}`,
		`{"ver":"1.0.0","of":"127.0.0.1","png":"` + png + `"}`,
		`{"ver":"secret","of":"a.example","png":"` + png + `"}`,
		`{"ver":"1.0.0","of":"a.example","png":"` + png + `","url":"http://a.example/secret"}`,
		`{"ver":"1.0.0","of":"a.example","png":"` + png + `"} `,
	} {
		if _, err := browserwire.ParseIcon([]byte(s)); err == nil {
			t.Error(s[:min(len(s), 90)])
		}
	}
	if v, err := browserwire.ParseDown([]byte(`{"want":"a.example"}`)); err != nil || v.Want != "a.example" {
		t.Fatal(v, err)
	}
	for _, s := range []string{`{"want":"a.example/x"}`, `{"want":"localhost"}`, `{"want":"10.0.0.1"}`, `{"want":1}`} {
		if _, err := browserwire.ParseDown([]byte(s)); err == nil {
			t.Error(s)
		}
	}
}
