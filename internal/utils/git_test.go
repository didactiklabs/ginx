package utils

import (
	"errors"
	"strings"
	"testing"
)

func TestRedactURL(t *testing.T) {
	for source, want := range map[string]string{
		"https://github.com/a/b":             "https://github.com/a/b",
		"https://user:secret@github.com/a/b": "https://%2A%2A%2A@github.com/a/b",
		"https://ghp_token@github.com/a/b":   "https://%2A%2A%2A@github.com/a/b",
		"ssh://git@github.com/a/b":           "ssh://git@github.com/a/b",
		"git@github.com:a/b":                 "***@github.com:a/b",
		"/srv/repo":                          "/srv/repo",
	} {
		if got := RedactURL(source); got != want {
			t.Errorf("%s: got %s, want %s", source, got, want)
		}
	}
}

func TestRedactError(t *testing.T) {
	source := "https://user:secret@github.com/a/b"
	err := RedactError(errors.New(`Get "https://user:secret@github.com/a/b/info/refs": secret refused`), source)
	if strings.Contains(err.Error(), "secret") {
		t.Fatal(err)
	}
	if RedactError(nil, source) != nil {
		t.Fatal("nil error changed")
	}
}
