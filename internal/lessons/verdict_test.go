package lessons

import (
	"math"
	"math/big"
	"testing"
)

func TestJudge(t *testing.T) {
	const none = -1 // no expected and no needed number
	for _, c := range []struct {
		name          string
		before, after Tally
		want          Verdict
		expected      float64
		needed        int64
	}{
		// The lessons of 2026-12-28.
		{"lesson 1", Tally{38, 261}, Tally{3, 20}, TooEarly, 2.912, 1},
		{"lesson 2", Tally{7, 258}, Tally{2, 23}, TooEarly, 0.624, 88},
		{"lesson 7", Tally{5, 156}, Tally{}, TooEarly, 0, 94},
		{"lesson 10", Tally{37, 475}, Tally{2, 47}, NoChange, 3.661, 0},
		{"lesson 12", Tally{14, 474}, Tally{0, 48}, TooEarly, 1.418, 54},

		{"worse", Tally{23, 235}, Tally{11, 38}, GotWorse, 3.719, 0},
		{"helped", Tally{24, 289}, Tally{1, 96}, Helped, 7.972, 0},
		{"none of 20", Tally{37, 475}, Tally{0, 20}, TooEarly, 1.558, 19},
		{"none of 40", Tally{37, 475}, Tally{0, 40}, NoChange, 3.116, 0},
		{"none of 70", Tally{37, 475}, Tally{0, 70}, Helped, 5.453, 0},

		{"no cases at all", Tally{0, 300}, Tally{0, 200}, TooEarly, none, none},
		{"new problem", Tally{0, 300}, Tally{3, 20}, GotWorse, none, none},
		{"new problem, 2 cases", Tally{0, 300}, Tally{2, 4}, TooEarly, none, none},
		{"new problem, may be chance", Tally{0, 30}, Tally{3, 30}, TooEarly, none, none},
		{"no issues before", Tally{}, Tally{20, 20}, TooEarly, none, none},
		{"no issues at all", Tally{}, Tally{}, TooEarly, none, none},

		{"worse before 3 are expected", Tally{2, 200}, Tally{6, 20}, GotWorse, 0.2, 280},
		{"exactly 3 expected", Tally{30, 100}, Tally{3, 10}, NoChange, 3, 0},
		{"one issue short of 3", Tally{30, 100}, Tally{3, 9}, TooEarly, 2.7, 1},
		{"a case in every issue", Tally{5, 5}, Tally{5, 5}, NoChange, 5, 0},
		{"thousands, helped", Tally{800, 10000}, Tally{320, 5000}, Helped, 400, 0},
		{"thousands, worse", Tally{400, 5000}, Tally{480, 5000}, GotWorse, 400, 0},
		{"thousands, no change", Tally{400, 5000}, Tally{420, 5000}, NoChange, 400, 0},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := Judge(c.before, c.after)
			if got.Verdict != c.want {
				t.Errorf("verdict = %s, want %s", got.Verdict, c.want)
			}
			if c.needed == none {
				if got.Expected != nil || got.Needed != nil {
					t.Errorf("expected, needed = %v, %v, want none", got.Expected, got.Needed)
				}
				return
			}
			if got.Expected == nil || math.Abs(*got.Expected-c.expected) > 0.001 {
				t.Errorf("expected = %v, want %v", got.Expected, c.expected)
			}
			if got.Needed == nil || *got.Needed != c.needed {
				t.Errorf("needed = %v, want %d", got.Needed, c.needed)
			}
		})
	}
}

// TestChance compares both directions with exact arithmetic.
func TestChance(t *testing.T) {
	exact := func(b, a Tally, more bool) float64 {
		cases, total := b.Cases+a.Cases, b.Total+a.Total
		sum := new(big.Int)
		for k := range min(cases, a.Total) + 1 {
			if cases-k <= b.Total && (more && k >= a.Cases || !more && k <= a.Cases) {
				sum.Add(sum, new(big.Int).Mul(new(big.Int).Binomial(a.Total, k), new(big.Int).Binomial(b.Total, cases-k)))
			}
		}
		p, _ := new(big.Rat).SetFrac(sum, new(big.Int).Binomial(total, cases)).Float64()
		return p
	}
	for _, c := range [][2]Tally{
		{{38, 261}, {3, 20}}, {{23, 235}, {11, 38}}, {{24, 289}, {1, 96}}, {{37, 475}, {0, 40}}, {{0, 300}, {3, 20}},
		{{5, 5}, {5, 5}}, {{4, 5}, {1, 5}}, {{0, 0}, {2, 3}}, {{0, 0}, {0, 0}},
		{{400, 5000}, {460, 5000}}, {{800, 10000}, {320, 5000}},
	} {
		for more, got := range map[bool]float64{true: chanceOfMore(c[0], c[1]), false: chanceOfFewer(c[0], c[1])} {
			if want := exact(c[0], c[1], more); math.Abs(got-want) > 1e-8*want {
				t.Errorf("%v, more %v: chance = %g, want %g", c, more, got, want)
			}
		}
	}
}
