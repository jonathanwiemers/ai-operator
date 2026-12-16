package ui

import (
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/research/store"
)

// checkStoreOr runs storeOr's three cases for the reader type R: an
// override wins, without one the store comes back as an R, and a nil store
// is a nil R.
func checkStoreOr[R comparable](t *testing.T) {
	t.Helper()
	override, st := new(store.Store), new(store.Store)
	var none R

	if got := storeOr(any(override).(R), st); any(got) != any(override) {
		t.Errorf("override set: got %v, want the override %p", got, override)
	}
	if got := storeOr(none, st); any(got) != any(st) {
		t.Errorf("no override: got %v, want the store %p", got, st)
	}
	got := storeOr(none, nil)
	if got != none {
		t.Errorf("no override, nil store: got %#v, want a nil %T", got, &none)
	}
	if any(got) != nil {
		t.Errorf("no override, nil store: got an R holding %#v, want nil", got)
	}
}

func TestStoreOr(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*testing.T)
	}{
		{"costReader", checkStoreOr[costReader]},
		{"pushStore", checkStoreOr[pushStore]},
		{"milestoneDetailReader", checkStoreOr[milestoneDetailReader]},
		{"pauseReader", checkStoreOr[pauseReader]},
		{"milestoneLister", checkStoreOr[milestoneLister]},
		{"spendReader", checkStoreOr[spendReader]},
	} {
		t.Run(tc.name, tc.run)
	}
}
