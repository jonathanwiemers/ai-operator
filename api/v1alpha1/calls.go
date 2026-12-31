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

// MaxReviewRounds and MaxReviewFindings are how many entries
// status.run.reviewRounds and status.run.reviewFindings keep.
const (
	MaxReviewRounds   = 20
	MaxReviewFindings = 50
)

// LastReviewRound is the highest review round of run that st knows, 0
// without one. An operator with an older CRD drops ReviewRounds, so the
// findings count as well.
func LastReviewRound(st *RunStatus, run int64) int32 {
	last := int32(0)
	for _, r := range st.ReviewRounds {
		if r.Run == run {
			last = max(last, r.Round)
		}
	}
	for _, f := range st.ReviewFindings {
		if f.Run == run {
			last = max(last, f.Round)
		}
	}
	return last
}

// AppendReviewRound appends the round with its findings fs, which get its run
// and number. Rounds are appended in order, so a number st knows already was
// written before (a status patch that failed only in its answer): nothing
// changes then.
//
// The entries of other runs are dropped: the rounds' with every round, the
// findings' with one that has findings. The newest MaxReviewRounds and
// MaxReviewFindings stay, in round order. Findings that do not fit are cut
// from the end of their round, because a finding's position in its round is
// part of its key in the research database.
func AppendReviewRound(st *RunStatus, round ReviewRound, fs []ReviewFinding) {
	if round.Round <= LastReviewRound(st, round.Run) {
		return
	}
	kept := slices.DeleteFunc(slices.Clone(st.ReviewRounds), func(r ReviewRound) bool { return r.Run != round.Run })
	kept = append(kept, round)
	st.ReviewRounds = kept[max(0, len(kept)-MaxReviewRounds):]
	if len(fs) == 0 {
		return
	}
	var rounds [][]ReviewFinding // of this run, oldest first
	last := int32(0)
	for _, f := range st.ReviewFindings {
		if f.Run != round.Run {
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
		added[i].Run, added[i].Round = round.Run, round.Round
	}
	rounds = append(rounds, added)
	room := MaxReviewFindings
	for i := len(rounds) - 1; i >= 0; i-- {
		rounds[i] = rounds[i][:min(len(rounds[i]), room)]
		room -= len(rounds[i])
	}
	st.ReviewFindings = slices.Concat(rounds...)
}

// The bounds of an IssueBrief and a MergeRequestChange, as in their schemas:
// the texts in characters, MaxBriefAcceptance in points.
const (
	MaxBriefGoal       = 300
	MaxBriefPoint      = 240
	MaxBriefAcceptance = 12
	MaxChangeWhy       = 600
	MaxChangeWhat      = 1500
)
