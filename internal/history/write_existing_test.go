package history

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/go-logr/logr/funcr"
	"k8s.io/utils/clock"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// TestWriteExistingRows covers the error and batch paths shared by
// writeExisting, writeExistingFindings and writeExistingEvents.
func TestWriteExistingRows(t *testing.T) {
	t.Run("calls", func(t *testing.T) {
		testWriteExistingRows(t, "agent calls", "calls", func(n int) []store.Call {
			rows := make([]store.Call, n)
			for i := range rows {
				rows[i].Key = fmt.Sprintf("c%d", i)
			}
			return rows
		})
	})
	t.Run("findings", func(t *testing.T) {
		testWriteExistingRows(t, "review findings", "findings", func(n int) []store.Finding {
			rows := make([]store.Finding, n)
			for i := range rows {
				rows[i].Key = fmt.Sprintf("f%d", i)
			}
			return rows
		})
	})
	t.Run("events", func(t *testing.T) {
		testWriteExistingRows(t, "checkpoints", "events", func(n int) []store.Event {
			rows := make([]store.Event, n)
			for i := range rows {
				rows[i].Key = fmt.Sprintf("e%d", i)
			}
			return rows
		})
	})
}

func testWriteExistingRows[T any](t *testing.T, noun, key string, makeRows func(int) []T) {
	t.Helper()
	listErr := errors.New("list failed")
	insertErr := errors.New("insert failed")

	cases := []struct {
		name       string
		list       func(context.Context) ([]T, error)
		ctx        context.Context
		insertErr  error
		insertN    int64
		wantPrep   int
		wantChunks int
		wantLog    string // substring that must appear
		wantNoLog  string
	}{
		{name: "nil list"},
		{
			name:      "list error",
			list:      func(context.Context) ([]T, error) { return nil, listErr },
			wantLog:   "listing the " + noun + " of existing tasks",
			wantNoLog: "wrote ",
		},
		{
			name:      "insert error",
			list:      func(context.Context) ([]T, error) { return makeRows(1), nil },
			insertErr: insertErr, wantPrep: 1, wantChunks: 1,
			wantLog: noun + " of existing tasks lost", wantNoLog: "wrote ",
		},
		{
			name: "insert error when ctx done",
			list: func(context.Context) ([]T, error) { return makeRows(1), nil },
			ctx: func() context.Context {
				c, cancel := context.WithCancel(context.Background())
				cancel()
				return c
			}(),
			insertErr: insertErr, wantPrep: 1, wantChunks: 1,
			wantNoLog: noun + " of existing tasks lost",
		},
		{
			name:    "batches",
			list:    func(context.Context) ([]T, error) { return makeRows(batchSize + 1), nil },
			insertN: 1, wantPrep: batchSize + 1, wantChunks: 2,
			wantLog: "wrote " + noun + " of existing tasks",
		},
		{
			name:     "nothing written",
			list:     func(context.Context) ([]T, error) { return makeRows(1), nil },
			wantPrep: 1, wantChunks: 1, wantNoLog: "wrote ",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var logs []string
			r := NewRecorder(readyDB{}, time.Hour, clock.RealClock{},
				funcr.New(func(prefix, args string) { logs = append(logs, prefix+" "+args) }, funcr.Options{}))
			ctx := tc.ctx
			if ctx == nil {
				ctx = context.Background()
			}
			var prepared, chunks int
			var sizes []int
			writeExistingRows(ctx, r, tc.list,
				func(*T) { prepared++ },
				func(_ *store.Store, _ context.Context, rows []T) (int64, error) {
					chunks++
					sizes = append(sizes, len(rows))
					if tc.insertErr != nil {
						return 0, tc.insertErr
					}
					return tc.insertN, nil
				}, noun, key)
			if prepared != tc.wantPrep || chunks != tc.wantChunks {
				t.Errorf("prepared %d chunks %d sizes %v, want prep %d chunks %d",
					prepared, chunks, sizes, tc.wantPrep, tc.wantChunks)
			}
			joined := strings.Join(logs, "\n")
			if tc.wantLog != "" && !strings.Contains(joined, `"`+tc.wantLog+`"`) {
				t.Errorf("logs %q missing %q", joined, tc.wantLog)
			}
			if tc.wantNoLog != "" && strings.Contains(joined, tc.wantNoLog) {
				t.Errorf("logs %q unexpectedly contain %q", joined, tc.wantNoLog)
			}
			if tc.name == "batches" && (len(sizes) != 2 || sizes[0] != batchSize || sizes[1] != 1) {
				t.Errorf("chunk sizes %v, want [%d 1]", sizes, batchSize)
			}
			if tc.name == "insert error" && !strings.Contains(joined, key) {
				t.Errorf("logs %q missing key %q", joined, key)
			}
		})
	}
}
