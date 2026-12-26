// Command changelog writes release notes from the Conventional Commits
// between two tags.
//
//	go run ./cmd/changelog -from v0.1.6 -to v0.2.0
//	go run ./cmd/changelog -to v0.2.0
package main

import (
	"flag"
	"fmt"
	"log"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"unicode"
)

type commit struct {
	Type     string
	Scope    string
	Message  string
	Breaking bool
	Subject  string
}

// groups lists the commit types that get their own heading, in order.
var groups = []struct{ Type, Title string }{
	{"feat", "Features"},
	{"fix", "Bug fixes"},
	{"perf", "Performance"},
	{"refactor", "Refactoring"},
	{"docs", "Documentation"},
	{"style", "Style"},
	{"test", "Tests"},
	{"build", "Build"},
	{"ci", "CI"},
	{"chore", "Chore"},
	{"revert", "Reverts"},
}

var conventional = regexp.MustCompile(`^([a-z]+)(?:\(([^)]+)\))?(!)?:\s+(.+)$`)

func parse(subject string) commit {
	commit := commit{Subject: subject, Message: subject}
	match := conventional.FindStringSubmatch(subject)
	if match == nil {
		return commit
	}
	for _, group := range groups {
		if match[1] == group.Type {
			commit.Type = match[1]
			commit.Scope = match[2]
			commit.Breaking = match[3] == "!"
			commit.Message = strings.TrimSpace(match[4])
			return commit
		}
	}
	return commit
}

func render(commits []commit) string {
	var out strings.Builder
	out.WriteString("## Changelog\n")
	if len(commits) == 0 {
		out.WriteString("\nNo changes.\n")
		return out.String()
	}
	writeGroup := func(title string, items []commit, message func(commit) string) {
		if len(items) == 0 {
			return
		}
		out.WriteString("\n### " + title + "\n\n")
		for _, item := range items {
			out.WriteString("- ")
			if item.Scope != "" {
				out.WriteString("**" + item.Scope + ":** ")
			}
			out.WriteString(upperFirst(message(item)) + "\n")
		}
	}
	var breaking, other []commit
	byType := map[string][]commit{}
	for _, item := range commits {
		switch {
		case item.Breaking:
			breaking = append(breaking, item)
		case item.Type != "":
			byType[item.Type] = append(byType[item.Type], item)
		default:
			other = append(other, item)
		}
	}
	writeGroup("Breaking changes", breaking, func(item commit) string { return item.Message })
	for _, group := range groups {
		writeGroup(group.Title, byType[group.Type], func(item commit) string { return item.Message })
	}
	writeGroup("Other changes", other, func(item commit) string { return item.Subject })
	return out.String()
}

func upperFirst(text string) string {
	runes := []rune(text)
	if len(runes) == 0 {
		return text
	}
	runes[0] = unicode.ToUpper(runes[0])
	return string(runes)
}

func subjects(from, to string) ([]string, error) {
	rangeSpec := to
	if from != "" {
		rangeSpec = from + ".." + to
	}
	command := exec.Command("git", "log", "--no-merges", "--format=%s%x1e", rangeSpec)
	command.Stderr = os.Stderr
	output, err := command.Output()
	if err != nil {
		return nil, fmt.Errorf("git log %s: %w", rangeSpec, err)
	}
	var subjects []string
	for _, subject := range strings.Split(string(output), "\x1e") {
		if subject = strings.TrimSpace(subject); subject != "" {
			subjects = append(subjects, subject)
		}
	}
	return subjects, nil
}

func main() {
	from := flag.String("from", "", "start tag or commit (empty means the first commit)")
	to := flag.String("to", "HEAD", "end tag or commit")
	flag.Parse()
	list, err := subjects(*from, *to)
	if err != nil {
		log.Fatal(err)
	}
	commits := make([]commit, len(list))
	for index, subject := range list {
		commits[index] = parse(subject)
	}
	fmt.Print(render(commits))
}
