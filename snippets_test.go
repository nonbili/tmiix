package main

import (
	"os/exec"
	"strings"
	"testing"
)

func TestBuildSnippetContentTrimsTrailingWhitespace(t *testing.T) {
	body := "  printf '<%s>\\n' \\ \t\r\n    hello\t \r\n\r\n \t"
	got := buildSnippetContent(body, tabNew, "box")
	want := "#!/bin/sh\n# tab: new-tab\n# target: box\n  printf '<%s>\\n' \\\n    hello\n"
	if got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}

	// Verify the saved continuation still produces a single command.
	cmd := exec.Command("sh")
	cmd.Stdin = strings.NewReader(got)
	output, err := cmd.CombinedOutput()
	if err != nil || string(output) != "<hello>\n" {
		t.Fatalf("script output = %q, err = %v", output, err)
	}
}

func TestSaveSnippetKeepsOtherSnippets(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", "")
	a := &App{}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(a.SaveRunbook("", "book", tabCurrent, ""))
	must(a.SaveSnippet("book", "", "one", "echo 1", "", ""))
	must(a.SaveSnippet("book", "", "two", "echo 2", "", ""))
	if err := a.SaveSnippet("book", "", "one", "echo lost", "", ""); err == nil {
		t.Error("a new snippet replaced another")
	}
	if err := a.SaveSnippet("book", "two", "one", "echo lost", "", ""); err == nil {
		t.Error("a renamed snippet replaced another")
	}
	must(a.SaveSnippet("book", "two", "two", "echo 2b", "", ""))
	must(a.SaveSnippet("book", "two", "three", "echo 3", "", ""))

	books, err := a.ListRunbooks()
	must(err)
	got := map[string]string{}
	for _, book := range books {
		if book.Name == "book" {
			for _, snippet := range book.Snippets {
				got[snippet.Name] = strings.TrimSpace(snippet.Body)
			}
		}
	}
	if len(got) != 2 || got["one"] != "echo 1" || got["three"] != "echo 3" {
		t.Fatalf("snippets = %q", got)
	}
}

func TestSnippetKeepsItsShebang(t *testing.T) {
	body := "#!/usr/bin/env python3\nprint(1)\n"
	for _, tab := range []string{"", tabNew} {
		got := parseSnippet("book", "a.sh", buildSnippetContent(body, tab, ""), runbookMeta{Tab: tabCurrent})
		if got.Body != body || got.OwnTab != tab {
			t.Errorf("tab %q: got %q with tab %q", tab, got.Body, got.OwnTab)
		}
	}
}
