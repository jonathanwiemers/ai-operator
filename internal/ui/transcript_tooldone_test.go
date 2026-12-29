package ui

import "testing"

// The agent logs the end of each tool call for the operator; the transcript
// shows only its start.
func TestTranscriptDropsToolDone(t *testing.T) {
	if e, ok := parseLogLine([]byte(`{"level":"info","ts":"2026-12-29T10:00:00Z","msg":"tool done","rpc":"run","run":"t#1","tool":"Bash","durationMs":1200}`)); ok {
		t.Fatalf("must not be an entry: %+v", e)
	}
	if _, ok := parseLogLine([]byte(`{"level":"info","ts":"2026-12-29T10:00:00Z","msg":"agent uses a tool","rpc":"run","run":"t#1","tool":"Bash","input":"make"}`)); !ok {
		t.Fatal("the tool's start stays an entry")
	}
}
