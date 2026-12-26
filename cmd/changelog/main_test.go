package main

import (
	"strings"
	"testing"
)

func TestParse(t *testing.T) {
	for _, test := range []struct {
		subject string
		want    commit
	}{
		{"feat(ui): show missing portraits", commit{Type: "feat", Scope: "ui", Message: "show missing portraits", Subject: "feat(ui): show missing portraits"}},
		{"fix!: stop the crash", commit{Type: "fix", Message: "stop the crash", Breaking: true, Subject: "fix!: stop the crash"}},
		{"docs: update the readme", commit{Type: "docs", Message: "update the readme", Subject: "docs: update the readme"}},
		{"wip: try something", commit{Message: "wip: try something", Subject: "wip: try something"}},
		{"just a message", commit{Message: "just a message", Subject: "just a message"}},
	} {
		if got := parse(test.subject); got != test.want {
			t.Errorf("parse(%q) = %+v, want %+v", test.subject, got, test.want)
		}
	}
}

func TestRender(t *testing.T) {
	commits := []commit{
		parse("fix: correct the sort order"),
		parse("feat(ui): show missing mod portraits"),
		parse("feat(nexus)!: drop the unauthenticated download path"),
		parse("untidy commit subject"),
		parse("chore: bump the version"),
	}
	got := render(commits)
	for _, want := range []string{
		"## Changelog\n",
		"### Breaking changes\n\n- **nexus:** Drop the unauthenticated download path\n",
		"### Features\n\n- **ui:** Show missing mod portraits\n",
		"### Bug fixes\n\n- Correct the sort order\n",
		"### Chore\n\n- Bump the version\n",
		"### Other changes\n\n- Untidy commit subject\n",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("render() missing %q in:\n%s", want, got)
		}
	}
	features := strings.Index(got, "### Features")
	breaking := strings.Index(got, "### Breaking changes")
	if breaking < 0 || features < breaking {
		t.Errorf("breaking changes are not listed first:\n%s", got)
	}
	if strings.Contains(got[features:], "Drop the unauthenticated") {
		t.Errorf("breaking change repeated in its group:\n%s", got)
	}
}

func TestRenderNoCommits(t *testing.T) {
	if got, want := render(nil), "## Changelog\n\nNo changes.\n"; got != want {
		t.Fatalf("render(nil) = %q, want %q", got, want)
	}
}
