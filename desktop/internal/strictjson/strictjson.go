// Package strictjson decodes the small, explicitly tagged records used for
// preferences and IPC commands. Every field is required unless omitempty.
package strictjson

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"unicode/utf8"
)

var invalid = errors.New("invalid record")

// Decode rejects omitted fields, aliases (including case variants), duplicate
// keys, null and trailing data. encoding/json alone accepts all but the last.
func Decode(b []byte, dst any) error {
	if !utf8.Valid(b) {
		return invalid
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if !matches(dec, reflect.TypeOf(dst)) {
		return invalid
	}
	if _, err := dec.Token(); err != io.EOF {
		return invalid
	}
	return json.Unmarshal(b, dst)
}

func matches(dec *json.Decoder, t reflect.Type) bool {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	tok, err := dec.Token()
	if err != nil || tok == nil {
		return false
	}
	switch t.Kind() {
	case reflect.Struct:
		if tok != json.Delim('{') {
			return false
		}
		fields := make(map[string]reflect.Type, t.NumField())
		required := map[string]bool{}
		for i := 0; i < t.NumField(); i++ {
			f := t.Field(i)
			key, opt, _ := strings.Cut(f.Tag.Get("json"), ",")
			fields[key] = f.Type
			if opt != "omitempty" {
				required[key] = true
			}
		}
		for dec.More() {
			name, err := dec.Token()
			key, ok := name.(string)
			if err != nil || !ok || fields[key] == nil || !matches(dec, fields[key]) {
				return false
			}
			delete(fields, key)
			delete(required, key)
		}
		tok, err = dec.Token()
		return err == nil && tok == json.Delim('}') && len(required) == 0
	case reflect.Slice:
		if tok != json.Delim('[') {
			return false
		}
		for dec.More() {
			if !matches(dec, t.Elem()) {
				return false
			}
		}
		tok, err = dec.Token()
		return err == nil && tok == json.Delim(']')
	case reflect.Map:
		if tok != json.Delim('{') {
			return false
		}
		seen := map[any]bool{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil || seen[key] || !matches(dec, t.Elem()) {
				return false
			}
			seen[key] = true
		}
		tok, err = dec.Token()
		return err == nil && tok == json.Delim('}')
	default:
		// json.Unmarshal checks scalar types and integer ranges.
		_, delim := tok.(json.Delim)
		return !delim
	}
}
