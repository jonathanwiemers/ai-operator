package gitlabfake

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jonathanwiemers/ai-operator/internal/gitlab"
)

func TestGetRawFile(t *testing.T) {
	ctx := context.Background()
	f := New()
	f.Files = []string{"README.md", ".ai-operator/areas.yaml"}
	f.FileContents = map[string][]byte{
		".ai-operator/areas.yaml": []byte("areas:\n- name: Desk\n"),
	}

	b, err := f.GetRawFile(ctx, "group/app", ".ai-operator/areas.yaml", "ignored", 1024)
	if err != nil || string(b) != "areas:\n- name: Desk\n" {
		t.Fatalf("content: %q %v", b, err)
	}
	empty, err := f.GetRawFile(ctx, "group/app", "README.md", "", 1024)
	if err != nil || len(empty) != 0 {
		t.Fatalf("Files-only path: %q %v", empty, err)
	}
	if _, err := f.GetRawFile(ctx, "group/app", "missing.yaml", "", 1024); gitlab.StatusCode(err) != 404 {
		t.Fatalf("missing: %v", err)
	}
	if !slices.Equal(f.RawFileReads, []string{".ai-operator/areas.yaml", "README.md", "missing.yaml"}) {
		t.Fatalf("reads %v", f.RawFileReads)
	}

	f.RawFileError = errors.New("forced")
	if _, err := f.GetRawFile(ctx, "group/app", ".ai-operator/areas.yaml", "", 1024); !errors.Is(err, f.RawFileError) {
		t.Fatalf("RawFileError: %v", err)
	}
	f.RawFileError = nil

	if _, err := f.GetRawFile(ctx, "group/app", ".ai-operator/areas.yaml", "", 5); !errors.Is(err, gitlab.ErrFileTooLarge) {
		t.Fatalf("too large: %v", err)
	}
}

func TestProjectsGetRawFile(t *testing.T) {
	ctx := context.Background()
	p := NewProjects(New())
	b := p.Add("group/infra")
	b.FileContents = map[string][]byte{"a.txt": []byte("hi")}
	got, err := p.GetRawFile(ctx, "group/infra", "a.txt", "", 10)
	if err != nil || string(got) != "hi" {
		t.Fatalf("delegate: %q %v", got, err)
	}
	if _, err := p.GetRawFile(ctx, "group/missing", "a.txt", "", 10); gitlab.StatusCode(err) != 404 {
		t.Fatalf("unknown project: %v", err)
	}
}
