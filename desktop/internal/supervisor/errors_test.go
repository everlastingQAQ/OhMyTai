package supervisor

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"

	"ohmytai/backend/activity"
	"ohmytai/backend/activity/dayview"
	"ohmytai/desktop/internal/ipc"
)

func TestReadErrorClassificationIsPrivate(t *testing.T) {
	s := New(Deps{})
	defer s.Stop()
	for _, tc := range []struct {
		cause error
		code  string
		retry bool
	}{
		{errGateClosed, ipc.CodeUnavailable, false}, {activity.ErrClosed, ipc.CodeUnavailable, false},
		{errGateBusy, ipc.CodeBusy, true}, {activity.ErrBusy, ipc.CodeBusy, true},
		{errGateTime, ipc.CodeTimeout, true}, {context.DeadlineExceeded, ipc.CodeTimeout, true},
		{context.Canceled, ipc.CodeCanceled, false}, {dayview.ErrDate, ipc.CodeBadDate, false},
		{activity.ErrIncompatible, ipc.CodeIncompatible, false}, {activity.ErrUntrusted, ipc.CodeBusy, true},
		{activity.ErrStorage, ipc.CodeStorage, true}, {errors.New("synthetic-private"), ipc.CodeStorage, true},
	} {
		err := s.readError(fmt.Errorf("synthetic-private: %w", tc.cause))
		b, e := json.Marshal(err)
		var decoded ipc.Error
		if e != nil || bytes.Contains(b, []byte("synthetic-private")) || json.Unmarshal(b, &decoded) != nil || decoded.Code != tc.code || decoded.Retry != tc.retry {
			t.Fatal(tc.code, string(b))
		}
	}
}
