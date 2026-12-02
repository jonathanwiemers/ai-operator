package v1alpha1

import (
	"strings"
	"testing"
	"time"

	"k8s.io/apiextensions-apiserver/pkg/apiserver/schema/listtype"
	"k8s.io/apimachinery/pkg/util/validation/field"
)

func TestCreditPeriod(t *testing.T) {
	at := func(s string) time.Time {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for _, tc := range []struct {
		day              int
		now, since, next string
	}{
		{1, "2026-12-01T00:00:00Z", "2026-12-01T00:00:00Z", "2027-01-01T00:00:00Z"},
		{1, "2026-11-30T23:59:59Z", "2026-11-01T00:00:00Z", "2026-12-01T00:00:00Z"},
		{15, "2026-11-20T12:00:00Z", "2026-11-15T00:00:00Z", "2026-12-15T00:00:00Z"},
		{15, "2026-11-10T12:00:00Z", "2026-10-15T00:00:00Z", "2026-11-15T00:00:00Z"},
		{28, "2027-02-28T23:00:00Z", "2027-02-28T00:00:00Z", "2027-03-28T00:00:00Z"},
		{28, "2028-02-29T10:00:00Z", "2028-02-28T00:00:00Z", "2028-03-28T00:00:00Z"},
		{28, "2027-03-01T00:00:00Z", "2027-02-28T00:00:00Z", "2027-03-28T00:00:00Z"},
		{10, "2027-01-05T00:00:00Z", "2026-12-10T00:00:00Z", "2027-01-10T00:00:00Z"},
		{1, "2026-12-31T23:59:59Z", "2026-12-01T00:00:00Z", "2027-01-01T00:00:00Z"},
		// Unset is 1; another zone is read in UTC.
		{0, "2026-12-01T00:30:00+01:00", "2026-11-01T00:00:00Z", "2026-12-01T00:00:00Z"},
	} {
		since, next := CreditPeriod(tc.day, at(tc.now))
		if !since.Equal(at(tc.since)) || !next.Equal(at(tc.next)) {
			t.Errorf("CreditPeriod(%d, %s) = %s, %s, want %s, %s", tc.day, tc.now, since, next, tc.since, tc.next)
		}
	}
}

func TestAgentsCredit(t *testing.T) {
	a := AgentsSpec{Credits: []EngineCreditSpec{{Engine: EngineClaudeAPI, USD: "100", ResetDay: 3}}}
	if c, ok := a.Credit(EngineClaudeAPI); !ok || c.USD != "100" || c.ResetDay != 3 {
		t.Errorf("Credit(claude-api) = %+v, %v", c, ok)
	}
	if _, ok := a.Credit(EngineClaude); ok {
		t.Error("Credit(claude) found, want none")
	}
}

func TestCreditsSchema(t *testing.T) {
	crd := loadCRD(t, "agentprojects")
	admit := func(credits ...any) (map[string]any, []string) {
		obj := readSample(t, "agentproject.yaml", func(s string) string { return s })
		agents, _ := spec(obj)["agents"].(map[string]any)
		agents["credits"] = credits
		obj, errs := crd.admit(obj)
		// The API server's check of listType=map keys.
		for _, err := range listtype.ValidateListSetsAndMaps(field.NewPath(""), crd.structural, obj) {
			errs = append(errs, err.Error())
		}
		return obj, errs
	}
	obj, errs := admit(map[string]any{"engine": "claude-api", "usd": "100"})
	if len(errs) > 0 {
		t.Fatalf("errors %v", errs)
	}
	got := spec(obj)["agents"].(map[string]any)["credits"].([]any)[0].(map[string]any)
	if got["resetDay"] != int64(1) {
		t.Errorf("resetDay = %#v, want default 1", got["resetDay"])
	}
	for _, usd := range []string{"0.5", "12.50", "100"} {
		if _, errs := admit(map[string]any{"engine": "claude-api", "usd": usd, "resetDay": int64(28)}); len(errs) > 0 {
			t.Errorf("usd %s: errors %v", usd, errs)
		}
	}
	for name, tc := range map[string]struct {
		credits []any
		want    string
	}{
		"resetDay 0":  {[]any{map[string]any{"engine": "claude-api", "usd": "100", "resetDay": int64(0)}}, "resetDay"},
		"resetDay 29": {[]any{map[string]any{"engine": "claude-api", "usd": "100", "resetDay": int64(29)}}, "resetDay"},
		"usd 0":       {[]any{map[string]any{"engine": "claude-api", "usd": "0"}}, "usd"},
		"usd 0.00":    {[]any{map[string]any{"engine": "claude-api", "usd": "0.00"}}, "usd"},
		"usd -1":      {[]any{map[string]any{"engine": "claude-api", "usd": "-1"}}, "usd"},
		"usd $5":      {[]any{map[string]any{"engine": "claude-api", "usd": "$5"}}, "usd"},
		"no usd":      {[]any{map[string]any{"engine": "claude-api"}}, "usd"},
		"engine":      {[]any{map[string]any{"engine": "claude-pro", "usd": "5"}}, "engine"},
		"twice": {[]any{map[string]any{"engine": "claude-api", "usd": "100"},
			map[string]any{"engine": "claude-api", "usd": "50"}}, "Duplicate value"},
	} {
		if _, errs := admit(tc.credits...); !strings.Contains(strings.Join(errs, "\n"), tc.want) {
			t.Errorf("%s: errors %v, want one on %s", name, errs, tc.want)
		}
	}
}
