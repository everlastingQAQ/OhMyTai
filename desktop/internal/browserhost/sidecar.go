package browserhost

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"

	"ohmytai/desktop/internal/browserwire"
)

// ReadWhere reads the sidecar. It is read anew each time: OhMyTai may have
// been moved.
func ReadWhere(path string) (browserwire.Where, error) {
	var w browserwire.Where
	f, err := os.Open(path)
	if err != nil {
		return w, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, 8<<10))
	if err != nil {
		return w, err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if d.Decode(&w) != nil || w == (browserwire.Where{}) {
		return browserwire.Where{}, errors.New("browserhost: unreadable sidecar")
	}
	return w, nil
}
