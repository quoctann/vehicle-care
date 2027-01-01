// Package logtest captures log records for tests in the exact JSON form that
// production collects.
package logtest

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"sync"
	"testing"

	"github.com/quoctann/vehicle-care/server/internal/platform/logging"
)

// Records holds what a logger from New has written.
type Records struct {
	t      testing.TB
	mu     sync.Mutex
	buffer bytes.Buffer
}

// New returns a logger that records everything at or above level.
func New(t testing.TB, level slog.Level) (*slog.Logger, *Records) {
	records := &Records{t: t}
	return slog.New(logging.NewHandler(records, level)), records
}

func (r *Records) Write(line []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.buffer.Write(line)
}

// TakeAll returns the decoded records and forgets them.
func (r *Records) TakeAll() []map[string]any {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	var records []map[string]any
	for decoder := json.NewDecoder(&r.buffer); decoder.More(); {
		var record map[string]any
		if err := decoder.Decode(&record); err != nil {
			r.t.Fatalf("log record is not JSON: %v", err)
		}
		records = append(records, record)
	}
	r.buffer.Reset()
	return records
}
