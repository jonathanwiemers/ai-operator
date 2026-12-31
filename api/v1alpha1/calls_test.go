package v1alpha1

import (
	"fmt"
	"slices"
	"testing"
)

func seqs(calls []AgentCall) []int64 {
	var out []int64
	for _, c := range calls {
		out = append(out, c.Seq)
	}
	return out
}

func TestAppendCallsNumbersAfterLastSeq(t *testing.T) {
	var st RunStatus
	AppendCalls(&st, AgentCall{Kind: CallKindImplement}, AgentCall{Kind: CallKindReview, Seq: 99})
	AppendCalls(&st)
	AppendCalls(&st, AgentCall{Kind: CallKindFix})
	if got := seqs(st.Calls); len(got) != 3 || got[0] != 1 || got[1] != 2 || got[2] != 3 {
		t.Fatalf("seqs = %v, want [1 2 3]", got)
	}
	if st.LastCallSeq != 3 || st.Calls[2].Kind != CallKindFix {
		t.Fatalf("LastCallSeq = %d, calls %+v", st.LastCallSeq, st.Calls)
	}
}

func TestAppendCallsKeepsTheNewest(t *testing.T) {
	st := RunStatus{LastCallSeq: 7}
	for range 60 {
		AppendCalls(&st, AgentCall{Kind: CallKindReview, ContextSeries: []int64{1, 2}, SubagentTurns: []int32{0},
			Models: []CallModelUsage{{Model: "opus", OutputTokens: 5}}, OutputTokens: 5})
	}
	if len(st.Calls) != MaxCalls || st.LastCallSeq != 67 {
		t.Fatalf("%d calls, LastCallSeq %d; want %d and 67", len(st.Calls), st.LastCallSeq, MaxCalls)
	}
	if first, last := st.Calls[0].Seq, st.Calls[MaxCalls-1].Seq; first != 18 || last != 67 {
		t.Fatalf("seqs %d…%d, want 18…67", first, last)
	}
	for i, c := range st.Calls {
		withSeries := i >= MaxCalls-CallsWithSeries
		if (len(c.ContextSeries) > 0) != withSeries || (len(c.SubagentTurns) > 0) != withSeries {
			t.Errorf("call %d (seq %d): series %v, turns %v; want kept only on the newest %d", i, c.Seq, c.ContextSeries, c.SubagentTurns, CallsWithSeries)
		}
		if len(c.Models) != 1 || c.OutputTokens != 5 {
			t.Errorf("call %d lost its totals or models: %+v", i, c)
		}
	}
}

func TestAppendCallsDoesNotShareTheOldList(t *testing.T) {
	st := RunStatus{}
	AppendCalls(&st, AgentCall{Kind: CallKindSpec, ContextSeries: []int64{1}})
	old := st.Calls
	for range CallsWithSeries {
		AppendCalls(&st, AgentCall{Kind: CallKindSpec})
	}
	if len(old[0].ContextSeries) != 1 {
		t.Fatal("trimming the series changed the list the status had before")
	}
}

func TestAppendRunCheckpointKeepsTheNewest(t *testing.T) {
	var st RunStatus
	for i := range MaxRunCheckpoints + 3 {
		AppendRunCheckpoint(&st, RunCheckpoint{Reason: "pod-lost", Run: int64(i + 1)})
	}
	if n := len(st.RunCheckpoints); n != MaxRunCheckpoints {
		t.Fatalf("%d checkpoints, want %d", n, MaxRunCheckpoints)
	}
	if first, last := st.RunCheckpoints[0].Run, st.RunCheckpoints[MaxRunCheckpoints-1].Run; first != 4 || last != MaxRunCheckpoints+3 {
		t.Fatalf("runs %d…%d, want 4…%d (the oldest dropped)", first, last, MaxRunCheckpoints+3)
	}
}

func TestAppendReviewRoundKeepsTheNewestFindings(t *testing.T) {
	// round is n findings titled <name>0, <name>1, …
	round := func(name string, n int) []ReviewFinding {
		var fs []ReviewFinding
		for i := range n {
			fs = append(fs, ReviewFinding{Title: fmt.Sprintf("%s%d", name, i)})
		}
		return fs
	}
	type add struct {
		run int64
		fs  []ReviewFinding
	}
	for _, tc := range []struct {
		name string
		adds []add
		// want lists run/round:first title-last title(count) per round.
		want []string
	}{
		{"a clean round", []add{{1, nil}}, nil},
		{"a clean round counts", []add{{1, nil}, {1, round("a", 1)}}, []string{"1/2:a0-a0(1)"}},
		{"two rounds", []add{{1, round("a", 2)}, {1, round("b", 1)}}, []string{"1/1:a0-a1(2)", "1/2:b0-b0(1)"}},
		{"no findings keep the earlier ones", []add{{1, round("a", 2)}, {2, nil}}, []string{"1/1:a0-a1(2)"}},
		{"another run's are dropped", []add{{1, round("a", 2)}, {1, round("b", 2)}, {2, round("c", 1)}}, []string{"2/1:c0-c0(1)"}},
		{"30 + 30 cut the end of round 1", []add{{1, round("a", 30)}, {1, round("b", 30)}}, []string{"1/1:a0-a19(20)", "1/2:b0-b29(30)"}},
		{"a full round pushes the older ones out", []add{{1, round("a", 3)}, {1, round("b", 60)}, {1, round("c", 1)}},
			[]string{"1/2:b0-b48(49)", "1/3:c0-c0(1)"}},
		{"one round over the bound", []add{{1, round("a", 60)}}, []string{"1/1:a0-a49(50)"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var st RunStatus
			for _, a := range tc.adds {
				AppendReviewRound(&st, ReviewRound{Run: a.run, Round: LastReviewRound(&st, a.run) + 1}, a.fs)
				for _, f := range a.fs {
					if f.Run != 0 || f.Round != 0 {
						t.Fatalf("the caller's findings changed: %+v", f)
					}
				}
			}
			var got []string
			for fs := st.ReviewFindings; len(fs) > 0; {
				n := 1
				for n < len(fs) && fs[n].Run == fs[0].Run && fs[n].Round == fs[0].Round {
					n++
				}
				got = append(got, fmt.Sprintf("%d/%d:%s-%s(%d)", fs[0].Run, fs[0].Round, fs[0].Title, fs[n-1].Title, n))
				fs = fs[n:]
			}
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// roundNumbers lists the stored rounds as run/round.
func roundNumbers(st RunStatus) []string {
	var out []string
	for _, r := range st.ReviewRounds {
		out = append(out, fmt.Sprintf("%d/%d", r.Run, r.Round))
	}
	return out
}

func TestAppendReviewRoundKeepsTheRoundsOfOneRun(t *testing.T) {
	var st RunStatus
	AppendReviewRound(&st, ReviewRound{Run: 2, Round: 1}, []ReviewFinding{{Title: "a"}})
	AppendReviewRound(&st, ReviewRound{Run: 2, Round: 2}, nil)
	if got := roundNumbers(st); !slices.Equal(got, []string{"2/1", "2/2"}) {
		t.Fatalf("rounds %v, want the clean one too", got)
	}
	AppendReviewRound(&st, ReviewRound{Run: 3, Round: 1}, nil)
	if got := roundNumbers(st); !slices.Equal(got, []string{"3/1"}) {
		t.Fatalf("rounds %v, want those of run 3 only", got)
	}
	for i := range int32(MaxReviewRounds) {
		AppendReviewRound(&st, ReviewRound{Run: 3, Round: i + 2}, nil)
	}
	if got := roundNumbers(st); len(got) != MaxReviewRounds || got[0] != "3/2" || got[len(got)-1] != "3/21" {
		t.Fatalf("rounds %v, want the newest %d", got, MaxReviewRounds)
	}
}

// A status patch can reach the server although its answer is lost: the round
// is written again with the same number.
func TestAppendReviewRoundWritesARoundOnce(t *testing.T) {
	var st RunStatus
	for range 2 {
		AppendReviewRound(&st, ReviewRound{Run: 1, Round: 1}, []ReviewFinding{{Title: "a"}})
	}
	if len(st.ReviewRounds) != 1 || len(st.ReviewFindings) != 1 {
		t.Fatalf("rounds %+v, findings %+v, want one each", st.ReviewRounds, st.ReviewFindings)
	}
}

// The status of an older runner or CRD has findings only; a clean round has
// no findings.
func TestLastReviewRoundReadsRoundsAndFindings(t *testing.T) {
	st := RunStatus{ReviewRounds: []ReviewRound{{Run: 3, Round: 5}, {Run: 4, Round: 9}},
		ReviewFindings: []ReviewFinding{{Run: 2, Round: 7}, {Run: 3, Round: 4}}}
	for run, want := range map[int64]int32{1: 0, 2: 7, 3: 5} {
		if got := LastReviewRound(&st, run); got != want {
			t.Errorf("run %d: round %d, want %d", run, got, want)
		}
	}
}
