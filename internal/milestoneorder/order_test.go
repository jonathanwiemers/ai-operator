package milestoneorder

import (
	"reflect"
	"slices"
	"testing"

	aiv1 "github.com/jonathanwiemers/ai-operator/api/v1alpha1"
)

func TestEntryOf(t *testing.T) {
	for _, tc := range []struct {
		name string
		ap   *aiv1.AutopilotStatus
		want Entry
	}{
		{name: "no status: not done", want: Entry{IID: 7}},
		{name: "running", ap: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotRunning}, want: Entry{IID: 7}},
		{
			name: "planned: items, not done",
			ap:   &aiv1.AutopilotStatus{Phase: aiv1.AutopilotPaused, Items: []aiv1.AutopilotItem{{IID: 1}}},
			want: Entry{IID: 7, Started: true},
		},
		{
			name: "done with items is not started",
			ap:   &aiv1.AutopilotStatus{Phase: aiv1.AutopilotDone, Items: []aiv1.AutopilotItem{{IID: 1}}},
			want: Entry{IID: 7, Done: true},
		},
		{name: "done", ap: &aiv1.AutopilotStatus{Phase: aiv1.AutopilotDone}, want: Entry{IID: 7, Done: true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := EntryOf(7, &aiv1.AgentTask{Status: aiv1.AgentTaskStatus{Autopilot: tc.ap}}); !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	if got := EntryOf(7, nil); !reflect.DeepEqual(got, Entry{IID: 7}) {
		t.Fatalf("no spec task: got %+v", got)
	}
}

func TestNormalize(t *testing.T) {
	for _, tc := range []struct {
		name    string
		order   []int64
		entries []Entry
		want    []int64
	}{
		{name: "an empty list is filled by iid, done ones left out", entries: []Entry{{IID: 10}, {IID: 7}, {IID: 8, Done: true}, {IID: 9}}, want: []int64{7, 9, 10}},
		{name: "new ones join at the bottom by iid", order: []int64{7, 5}, entries: []Entry{{IID: 9}, {IID: 5}, {IID: 8}, {IID: 7}}, want: []int64{7, 5, 8, 9}},
		{name: "done ones are dropped", order: []int64{6, 5, 7}, entries: []Entry{{IID: 5}, {IID: 6, Done: true}, {IID: 7}}, want: []int64{5, 7}},
		{name: "closed or off-autopilot ones are dropped", order: []int64{6, 5, 7}, entries: []Entry{{IID: 5}, {IID: 7}}, want: []int64{5, 7}},
		{name: "duplicates are dropped", order: []int64{7, 5, 7}, entries: []Entry{{IID: 5}, {IID: 7}}, want: []int64{7, 5}},
		{name: "nothing open", order: []int64{5}, entries: []Entry{{IID: 5, Done: true}}, want: []int64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.order)
			if got := Normalize(tc.order, tc.entries); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if !slices.Equal(tc.order, before) {
				t.Fatalf("the order changed: %v", tc.order)
			}
		})
	}
}

func TestRankAndAhead(t *testing.T) {
	for _, tc := range []struct {
		name    string
		order   []int64
		entries []Entry
		rank    []int64
		ahead   map[int64][]int64
	}{
		{
			name:    "list order",
			order:   []int64{10, 7, 9},
			entries: []Entry{{IID: 7}, {IID: 9}, {IID: 10}},
			rank:    []int64{10, 7, 9},
			ahead:   map[int64][]int64{10: nil, 7: {10}, 9: {10, 7}},
		},
		{
			name:    "unlisted ones at the bottom by iid",
			order:   []int64{9},
			entries: []Entry{{IID: 11}, {IID: 7}, {IID: 9}},
			rank:    []int64{9, 7, 11},
			ahead:   map[int64][]int64{9: nil, 7: {9}, 11: {9, 7}},
		},
		{
			name:    "an empty list ranks by iid",
			entries: []Entry{{IID: 9}, {IID: 7}, {IID: 10}},
			rank:    []int64{7, 9, 10},
			ahead:   map[int64][]int64{7: nil, 9: {7}, 10: {7, 9}},
		},
		{
			name:    "done entries hold back nothing and get the list of where they would rank",
			order:   []int64{10, 7, 9, 11},
			entries: []Entry{{IID: 7, Done: true}, {IID: 9}, {IID: 10, Done: true}, {IID: 11}},
			rank:    []int64{9, 11},
			ahead:   map[int64][]int64{10: nil, 7: nil, 9: nil, 11: {9}},
		},
		{
			name:    "listed iids without an entry are skipped",
			order:   []int64{4, 9, 7},
			entries: []Entry{{IID: 7}, {IID: 9}},
			rank:    []int64{9, 7},
			ahead:   map[int64][]int64{9: nil, 7: {9}},
		},
		{
			name:  "no entries",
			order: []int64{5},
			ahead: map[int64][]int64{},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := Rank(tc.order, tc.entries); !slices.Equal(got, tc.rank) {
				t.Fatalf("Rank: got %v, want %v", got, tc.rank)
			}
			got := Ahead(tc.order, tc.entries)
			if len(got) != len(tc.ahead) {
				t.Fatalf("Ahead: got %v, want %v", got, tc.ahead)
			}
			for iid, want := range tc.ahead {
				if g, ok := got[iid]; !ok || !slices.Equal(g, want) {
					t.Fatalf("Ahead %%%d: got %v, want %v (all: %v)", iid, g, want, got)
				}
			}
		})
	}
}

func TestRankLeavesInputAlone(t *testing.T) {
	entries := []Entry{{IID: 9}, {IID: 7}, {IID: 8}}
	order := []int64{8, 9}
	before, orderBefore := slices.Clone(entries), slices.Clone(order)
	Rank(order, entries)
	Ahead(order, entries)
	if !reflect.DeepEqual(entries, before) || !slices.Equal(order, orderBefore) {
		t.Fatalf("the input is sorted in place: %v, %v", entries, order)
	}
}

func TestRunOrder(t *testing.T) {
	for _, tc := range []struct {
		name    string
		order   []int64
		entries []Entry
		want    []int64
	}{
		{
			name:    "started first, then the rest in stored order; done left out",
			order:   []int64{12, 8, 9, 7},
			entries: []Entry{{IID: 7}, {IID: 5, Done: true}, {IID: 12}, {IID: 9, Started: true}, {IID: 8}},
			want:    []int64{9, 12, 8, 7},
		},
		{
			name:    "a started milestone stays ahead of one moved before it",
			order:   []int64{10, 11},
			entries: []Entry{{IID: 10}, {IID: 11, Started: true}},
			want:    []int64{11, 10},
		},
		{
			name:    "several started in stored order",
			order:   []int64{14, 9, 6, 8},
			entries: []Entry{{IID: 14, Started: true}, {IID: 6, Started: true}, {IID: 9}, {IID: 8}},
			want:    []int64{14, 6, 9, 8},
		},
		{name: "no entries", want: []int64{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := slices.Clone(tc.entries)
			if got := RunOrder(tc.order, tc.entries); !slices.Equal(got, tc.want) {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
			if !reflect.DeepEqual(tc.entries, before) {
				t.Fatalf("the input changed: %v", tc.entries)
			}
		})
	}
}
