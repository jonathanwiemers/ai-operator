package lessons

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

// mark is an entry of the answer; without refs it has none.
func mark(lesson int64, refs ...string) aiv1.LessonRecurrence {
	return aiv1.LessonRecurrence{Lesson: lesson, Refs: refs}
}

func TestCheckRecurrences(t *testing.T) {
	type R = aiv1.LessonRecurrence
	live := []aiv1.LiveLesson{{ID: 3}, {ID: 8}}
	long := strings.Repeat("x", 500)
	for name, tc := range map[string]struct {
		answer  []R
		want    []R
		dropped []string
	}{
		"no answer":    {},
		"empty answer": {answer: []R{}},
		"two lessons":  {answer: []R{mark(8, "E2"), mark(3, "E5", "E1")}, want: []R{mark(8, "E2"), mark(3, "E5", "E1")}},
		"an unknown id": {answer: []R{mark(99, "E1"), mark(3, "E1")}, want: []R{mark(3, "E1")},
			dropped: []string{"mark for lesson 99: the run was not asked for it"}},
		"a ref that is not in the digest": {answer: []R{mark(3, "E9", "E1")}, want: []R{mark(3, "E1")},
			dropped: []string{`mark for lesson 3: its evidence "E9" is not in the digest`}},
		"only such refs": {answer: []R{mark(3, "E9", "a\nb")},
			dropped: []string{`mark for lesson 3: its evidence "E9" is not in the digest`, `mark for lesson 3: its evidence "a\nb" is not in the digest`}},
		"a long ref":    {answer: []R{mark(3, long)}, dropped: []string{"mark for lesson 3: its evidence " + quote(long) + " is not in the digest"}},
		"a repeated id": {answer: []R{mark(3, "E1"), mark(8, "E1"), mark(3, "E2", "E1"), mark(3)}, want: []R{mark(3, "E1", "E2"), mark(8, "E1")}},
		"repeated refs": {answer: []R{mark(3, "E1", "E1", "E9", "E9")}, want: []R{mark(3, "E1")},
			dropped: []string{`mark for lesson 3: its evidence "E9" is not in the digest`}},
		"no refs": {answer: []R{mark(3)}, dropped: []string{"mark for lesson 3: it has no evidence"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, dropped := CheckRecurrences(tc.answer, checkDigest(), live)
			if !reflect.DeepEqual(got, tc.want) || !slices.Equal(dropped, tc.dropped) {
				t.Errorf("%+v, dropped %q\nwant %+v, dropped %q", got, dropped, tc.want, tc.dropped)
			}
		})
	}
	if got := quote(long); len(got) > 100 {
		t.Errorf("a ref is not cut: %d bytes", len(got))
	}
}

func TestJoinDropped(t *testing.T) {
	p, m := []string{`"a": x`, `"b": x`}, []string{"mark for lesson 1: x", "mark for lesson 2: x"}
	for name, tc := range map[string]struct {
		proposals, marks []string
		limit            int
		want             []string
		summary          string
	}{
		"none":              {limit: 2, summary: "0 proposals"},
		"proposals only":    {p, nil, 2, p, `0 proposals, 2 dropped: "a": x; "b": x`},
		"one mark":          {nil, m[:1], 2, m[:1], "0 proposals; 1 mark dropped: mark for lesson 1: x"},
		"both":              {p[:1], m, 3, []string{p[0], m[0], m[1]}, `0 proposals, 1 dropped: "a": x; 2 marks dropped: mark for lesson 1: x; mark for lesson 2: x`},
		"marks over it":     {p[:1], m, 2, []string{p[0], m[0], "mark: 1 more"}, `0 proposals, 1 dropped: "a": x; 2 marks dropped: mark for lesson 1: x; mark: 1 more`},
		"proposals over it": {p, m, 1, []string{p[0], "1 more", "mark: 2 more"}, `0 proposals, 2 dropped: "a": x; 1 more; 2 marks dropped: mark: 2 more`},
	} {
		got := JoinDropped(tc.proposals, tc.marks, tc.limit)
		if !slices.Equal(got, tc.want) {
			t.Errorf("%s: %q, want %q", name, got, tc.want)
		}
		if s := Summary(&aiv1.LessonsResult{Dropped: got}); s != tc.summary {
			t.Errorf("%s: summary %q, want %q", name, s, tc.summary)
		}
	}
}
