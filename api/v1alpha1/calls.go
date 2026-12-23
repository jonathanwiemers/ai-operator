package v1alpha1

import "slices"

// MaxCalls is how many calls status.run.calls keeps; CallsWithSeries of the
// newest keep their context series, so the status stays small.
const (
	MaxCalls        = 50
	CallsWithSeries = 10
)

// AppendCalls numbers calls after st.LastCallSeq and appends them to
// st.Calls, keeping the newest MaxCalls. All but the newest CallsWithSeries
// lose their context series and subagent turns; totals and models stay.
func AppendCalls(st *RunStatus, calls ...AgentCall) {
	if len(calls) == 0 {
		return
	}
	out := make([]AgentCall, 0, len(st.Calls)+len(calls))
	out = append(out, st.Calls...)
	for _, c := range calls {
		st.LastCallSeq++
		c.Seq = st.LastCallSeq
		out = append(out, c)
	}
	if n := len(out) - MaxCalls; n > 0 {
		out = out[n:]
	}
	for i := range len(out) - CallsWithSeries {
		out[i].ContextSeries, out[i].SubagentTurns = nil, nil
	}
	st.Calls = out
}

// MaxRunCheckpoints is how many checkpoints status.run.runCheckpoints keeps.
const MaxRunCheckpoints = 20

// AppendRunCheckpoint appends cp to st.RunCheckpoints, keeping the newest
// MaxRunCheckpoints.
func AppendRunCheckpoint(st *RunStatus, cp RunCheckpoint) {
	out := append(st.RunCheckpoints[:len(st.RunCheckpoints):len(st.RunCheckpoints)], cp)
	if n := len(out) - MaxRunCheckpoints; n > 0 {
		out = out[n:]
	}
	st.RunCheckpoints = out
}

// MaxReviewFindings is how many findings status.run.reviewFindings keeps.
const MaxReviewFindings = 50

// AppendReviewFindings appends fs, the findings of one review round of run,
// as the round after the highest one stored for that run, and drops the
// findings of other runs. Without findings nothing changes. The newest
// MaxReviewFindings stay, in round order: a round that does not fit is cut at
// its end, because a finding's position in its round is part of its key in
// the research database.
func AppendReviewFindings(st *RunStatus, run int64, fs []ReviewFinding) {
	if len(fs) == 0 {
		return
	}
	var rounds [][]ReviewFinding // of this run, oldest first
	last := int32(0)
	for _, f := range st.ReviewFindings {
		if f.Run != run {
			continue
		}
		if len(rounds) == 0 || f.Round != last {
			rounds = append(rounds, nil)
		}
		last = f.Round
		rounds[len(rounds)-1] = append(rounds[len(rounds)-1], f)
	}
	added := slices.Clone(fs)
	for i := range added {
		added[i].Run, added[i].Round = run, last+1
	}
	rounds = append(rounds, added)
	room := MaxReviewFindings
	for i := len(rounds) - 1; i >= 0; i-- {
		rounds[i] = rounds[i][:min(len(rounds[i]), room)]
		room -= len(rounds[i])
	}
	st.ReviewFindings = slices.Concat(rounds...)
}
