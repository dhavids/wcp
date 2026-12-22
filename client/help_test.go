package main

import (
	"strings"
	"testing"
)

func TestEveryKindHasHelp(t *testing.T) {
	for word := range kindNames {
		if findTopic(word) == nil {
			t.Errorf("kind %q has no help topic", word)
		}
	}
	for word := range verbTargets {
		if findTopic(word) == nil {
			t.Errorf("setting %q has no help topic", word)
		}
	}
}

func TestHelpOptionsParse(t *testing.T) {
	for _, option := range helpOptions {
		for _, name := range []string{option.short, option.long} {
			if name == "" {
				continue
			}
			args := []string{name}
			if option.arg != "" {
				args = append(args, "12")
			}
			if _, err := ParseArgs(args); err != nil {
				t.Errorf("%s: %v", name, err)
			}
		}
	}
	for _, topic := range helpTopics {
		for _, long := range topic.options {
			if findOption(long) == nil {
				t.Errorf("topic %s names unknown option %s", topic.name, long)
			}
		}
	}
}

func TestHelpWidth(t *testing.T) {
	texts := []string{Usage()}
	for i := range helpTopics {
		texts = append(texts, TopicHelp(&helpTopics[i]))
	}
	for _, text := range texts {
		for _, line := range strings.Split(text, "\n") {
			if len(line) > helpWidth {
				t.Errorf("line over %d characters: %q", helpWidth, line)
			}
		}
	}
}

func TestTopicFor(t *testing.T) {
	for typed, want := range map[string]string{
		"open inbox":    "inbox",
		"inbox":         "inbox",
		"rm request":    "requests",
		"update server": "server",
		"update":        "update",
		"set hotkey":    "hotkey",
		"get history":   "history",
		"post":          "inbox",
		"admin":         "admin",
		"list users":    "user",
		"report.pdf":    "",
	} {
		got := ""
		if topic := topicFor(strings.Fields(typed)); topic != nil {
			got = topic.name
		}
		if got != want {
			t.Errorf("topicFor(%q) = %q, want %q", typed, got, want)
		}
	}
}
