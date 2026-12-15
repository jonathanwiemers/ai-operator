package main

import (
	"strings"
	"testing"
)

func TestValidAgentLanguage(t *testing.T) {
	for _, s := range []string{"en", ""} {
		if err := validAgentLanguage(s); err != nil {
			t.Errorf("validAgentLanguage(%q) = %v, want nil", s, err)
		}
	}
	for _, s := range []string{"xx-!!"} {
		if err := validAgentLanguage(s); err == nil {
			t.Errorf("validAgentLanguage(%q) = nil, want an error", s)
		}
	}
}

func TestValidPercent(t *testing.T) {
	for v, want := range map[int]bool{0: false, 1: true, 80: true, 100: true, 101: false} {
		if got := validPercent(v); got != want {
			t.Errorf("validPercent(%d) = %v, want %v", v, got, want)
		}
	}
}

func TestCrossRepoConfig(t *testing.T) {
	limits, err := crossRepoConfig("my-group/**", "my-group/secrets", `[{"project":"my-group/infra/cluster","paths":["clusters/a/"]}]`)
	if err != nil || len(limits) != 1 || limits[0].Project != "my-group/infra/cluster" {
		t.Fatalf("crossRepoConfig = %+v, %v; want one limit", limits, err)
	}
	if limits, err := crossRepoConfig("", "", ""); err != nil || limits != nil {
		t.Fatalf("crossRepoConfig of empty flags = %+v, %v; want none", limits, err)
	}
	for _, tc := range []struct{ name, allowed, never, limits, want string }{
		{name: "whole tree", limits: `[{"project":"a/b","paths":["**"]}]`, want: "--cross-repo-path-limits"},
		{name: ".gitlab/", limits: `[{"project":"a/b","paths":[".gitlab/"]}]`, want: "matches .gitlab/"},
		{name: "bad JSON", limits: `[{`, want: "--cross-repo-path-limits"},
		{name: "bad allowed glob", allowed: "a/[b", want: "--cross-repo-allowed-projects"},
		{name: "bad never glob", never: "a/b c", want: "--cross-repo-never-projects"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := crossRepoConfig(tc.allowed, tc.never, tc.limits); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("crossRepoConfig = %v; want an error with %q", err, tc.want)
			}
		})
	}
}
