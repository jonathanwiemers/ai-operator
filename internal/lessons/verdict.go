package lessons

import "math"

// Verdict is what the counts before and after a lesson say about it.
type Verdict string

const (
	NotLive  Verdict = "notLive"
	TooEarly Verdict = "tooEarly"
	Helped   Verdict = "helped"
	GotWorse Verdict = "gotWorse"
	NoChange Verdict = "noChange"
)

const (
	// minCases is how many cases a verdict needs: expected ones, or for
	// GotWorse real ones. The window before a lesson grows below it too.
	minCases = 3
	// maxChance is the probability that chance alone explains the counts from
	// which on they prove nothing. The counts are checked again and again: at
	// 5% one in four useless lessons would get a verdict at some time.
	maxChance = 0.01
)

// Tally is how many issues or milestones there are, and in how many of them
// the problem came up.
type Tally struct {
	Cases int64 `json:"cases"`
	Total int64 `json:"total"`
}

// Judgement is Judge's result. Expected is how many cases there would be
// after the lesson at the share before, Needed how many more issues or
// milestones it takes until minCases are expected. Both are nil without a
// case before.
type Judgement struct {
	Verdict  Verdict
	Expected *float64
	Needed   *int64
}

// Judge compares the counts before and after a live lesson.
func Judge(before, after Tally) Judgement {
	j := Judgement{Verdict: NoChange}
	enough := false
	if before.Cases > 0 {
		expected := float64(before.Cases) * float64(after.Total) / float64(before.Total)
		needed := max(0, (minCases*before.Total+before.Cases-1)/before.Cases-after.Total)
		j.Expected, j.Needed = &expected, &needed
		enough = needed == 0
	}
	// The shares, compared without a division.
	b, a := before.Cases*after.Total, after.Cases*before.Total
	switch {
	case after.Cases >= minCases && a > b && chanceOfMore(before, after) < maxChance:
		j.Verdict = GotWorse
	case !enough:
		j.Verdict = TooEarly
	case a < b && chanceOfFewer(before, after) < maxChance:
		j.Verdict = Helped
	}
	return j
}

// chanceOfFewer and chanceOfMore are Fisher's exact test, one-sided: how
// likely as few or fewer, or as many or more, of all cases fall after the
// lesson when it changed nothing.

func chanceOfFewer(before, after Tally) float64 {
	return chance(before, after, max(0, after.Cases-before.Total+before.Cases), after.Cases)
}

func chanceOfMore(before, after Tally) float64 {
	return chance(before, after, after.Cases, min(after.Total, before.Cases+after.Cases))
}

// chance is the hypergeometric probability that from to to of all cases fall
// after the lesson. The terms are logarithms until they are summed, as the
// binomial coefficients of a few hundred issues overflow a float64.
func chance(before, after Tally, from, to int64) float64 {
	cases, total := before.Cases+after.Cases, before.Total+after.Total
	all := logChoose(total, cases)
	sum := 0.0
	for k := from; k <= to; k++ {
		sum += math.Exp(logChoose(after.Total, k) + logChoose(before.Total, cases-k) - all)
	}
	return min(sum, 1)
}

// logChoose is the logarithm of the binomial coefficient n over k.
func logChoose(n, k int64) float64 {
	lg := func(n int64) float64 {
		v, _ := math.Lgamma(float64(n) + 1)
		return v
	}
	return lg(n) - lg(k) - lg(n-k)
}
