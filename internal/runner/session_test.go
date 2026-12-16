package runner

import (
	"bytes"
	"encoding/json"
	"sync"
	"testing"
)

func TestWriteJSONLine(t *testing.T) {
	tests := []struct {
		name string
		v    any
	}{
		{
			name: "claude stream-json user message",
			v:    claudeUserMessage("hello"),
		},
		{
			name: "acp json-rpc request",
			v: map[string]any{
				"jsonrpc": "2.0",
				"id":      1,
				"method":  "session/prompt",
				"params": map[string]any{
					"sessionId": "sid-1",
					"prompt":    []map[string]any{{"type": "text", "text": "hello"}},
				},
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var mu sync.Mutex
			var buf bytes.Buffer
			if err := writeJSONLine(&mu, &buf, tt.v); err != nil {
				t.Fatal(err)
			}
			got := buf.Bytes()
			if len(got) == 0 || got[len(got)-1] != '\n' {
				t.Fatalf("want a trailing newline, got %q", got)
			}
			want, err := json.Marshal(tt.v)
			if err != nil {
				t.Fatal(err)
			}
			if !bytes.Equal(got[:len(got)-1], want) {
				t.Fatalf("line = %s, want %s", got[:len(got)-1], want)
			}
		})
	}
}
