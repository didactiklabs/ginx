package cmd

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"

	"github.com/didactiklabs/ginx/internal/utils"
)

type remote struct {
	t    *testing.T
	dir  string
	repo *git.Repository
}

func newRemote(t *testing.T) *remote {
	t.Helper()
	dir := t.TempDir()
	repo, err := git.PlainInitWithOptions(dir, &git.PlainInitOptions{
		InitOptions: git.InitOptions{DefaultBranch: plumbing.NewBranchReferenceName("main")},
	})
	if err != nil {
		t.Fatal(err)
	}
	r := &remote{t: t, dir: dir, repo: repo}
	r.commit("one")
	return r
}

func (r *remote) commit(content string) string {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, "file"), []byte(content), 0o600); err != nil {
		r.t.Fatal(err)
	}
	w, err := r.repo.Worktree()
	if err != nil {
		r.t.Fatal(err)
	}
	if _, err := w.Add("file"); err != nil {
		r.t.Fatal(err)
	}
	hash, err := w.Commit(content, &git.CommitOptions{Author: &object.Signature{Name: "t", Email: "t@example.com", When: time.Now()}})
	if err != nil {
		r.t.Fatal(err)
	}
	return hash.String()
}

func (r *remote) rewind(commit string) {
	r.t.Helper()
	w, err := r.repo.Worktree()
	if err != nil {
		r.t.Fatal(err)
	}
	if err := w.Reset(&git.ResetOptions{Commit: plumbing.NewHash(commit), Mode: git.HardReset}); err != nil {
		r.t.Fatal(err)
	}
}

func newWatcher(t *testing.T, r *remote, script string) (*watcher, string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "out")
	t.Setenv("OUT", out)
	return &watcher{
		source:         r.dir,
		branch:         "main",
		root:           t.TempDir(),
		command:        []string{"sh", "-c", script},
		interval:       time.Millisecond,
		networkTimeout: time.Minute,
	}, out
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return string(data)
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestCheckRunsOnlyOnNewCommits(t *testing.T) {
	r := newRemote(t)
	w, out := newWatcher(t, r, `cat file >> "$OUT"; echo " $GINX_COMMIT" >> "$OUT"`)
	must(t, w.check(t.Context()))
	if got := read(t, out); got != "" {
		t.Fatalf("ran without a change: %q", got)
	}
	commit := r.commit("two")
	must(t, w.check(t.Context()))
	must(t, w.check(t.Context()))
	if got := read(t, out); got != "two "+commit+"\n" {
		t.Fatalf("got %q", got)
	}
}

func TestCheckFollowsForcePush(t *testing.T) {
	r := newRemote(t)
	first, err := r.repo.Head()
	must(t, err)
	r.commit("two")
	w, out := newWatcher(t, r, `cat file >> "$OUT"`)
	must(t, w.check(t.Context()))
	r.rewind(first.Hash().String())
	r.commit("rewritten")
	must(t, w.check(t.Context()))
	if got := read(t, out); got != "rewritten" {
		t.Fatalf("got %q", got)
	}
}

func TestFailedCommandIsRetried(t *testing.T) {
	r := newRemote(t)
	w, out := newWatcher(t, r, `echo x >> "$OUT"; test "$(wc -l < "$OUT")" -ge 2`)
	must(t, w.check(t.Context()))
	r.commit("two")
	if err := w.check(t.Context()); err == nil {
		t.Fatal("expected the first run to fail")
	}
	must(t, w.check(t.Context()))
	must(t, w.check(t.Context()))
	if got := strings.Count(read(t, out), "x"); got != 2 {
		t.Fatalf("ran %d times", got)
	}
}

func TestStateFileAppliesCommitMissedBeforeRestart(t *testing.T) {
	r := newRemote(t)
	state := filepath.Join(t.TempDir(), "nested", "state")
	w, out := newWatcher(t, r, `cat file >> "$OUT"; ! grep -q two file`)
	w.stateFile = state
	must(t, w.check(t.Context()))
	commit := r.commit("two")
	if err := w.check(t.Context()); err == nil {
		t.Fatal("expected failure")
	}
	restarted, _ := newWatcher(t, r, "true")
	t.Setenv("OUT", out)
	restarted.command = []string{"sh", "-c", `echo retried >> "$OUT"`}
	restarted.stateFile = state
	must(t, restarted.check(t.Context()))
	if got := read(t, out); got != "onetworetried\n" {
		t.Fatalf("got %q", got)
	}
	recorded, err := utils.ReadState(state)
	must(t, err)
	if recorded != commit {
		t.Fatalf("state %q, want %q", recorded, commit)
	}
}

func TestMissingBranchDoesNotRunCommand(t *testing.T) {
	r := newRemote(t)
	w, out := newWatcher(t, r, `echo x >> "$OUT"`)
	must(t, w.check(t.Context()))
	w.branch = "gone"
	if err := w.check(t.Context()); err == nil {
		t.Fatal("expected an error")
	}
	if got := read(t, out); got != "" {
		t.Fatalf("ran: %q", got)
	}
}

func TestWatchSurvivesUnreachableRemote(t *testing.T) {
	r := newRemote(t)
	hidden := r.dir + "-hidden"
	must(t, os.Rename(r.dir, hidden))
	w, out := newWatcher(t, r, `cat file >> "$OUT"`)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.watch(ctx) }()
	time.Sleep(200 * time.Millisecond)
	must(t, os.Rename(hidden, r.dir))
	deadline := time.Now().Add(20 * time.Second)
	for i := 0; read(t, out) == "" && time.Now().Before(deadline); i++ {
		time.Sleep(200 * time.Millisecond)
		if i == 5 {
			r.commit("two")
		}
	}
	cancel()
	must(t, <-done)
	if got := read(t, out); got != "two" {
		t.Fatalf("got %q", got)
	}
}

func TestExitOnFailStopsWithCommandExitCode(t *testing.T) {
	r := newRemote(t)
	w, _ := newWatcher(t, r, "exit 7")
	w.exitOnFail = true
	w.stateFile = filepath.Join(t.TempDir(), "state")
	err := w.watch(t.Context())
	if err == nil || exitCode(err) != 7 {
		t.Fatalf("got %v", err)
	}
}

func TestRunOnceReportsFailure(t *testing.T) {
	r := newRemote(t)
	w, _ := newWatcher(t, r, "exit 3")
	if err := w.runOnce(t.Context()); err == nil || exitCode(err) != 3 {
		t.Fatalf("got %v", err)
	}
}

func TestShutdownTerminatesCommand(t *testing.T) {
	r := newRemote(t)
	w, out := newWatcher(t, r, `trap 'echo stopped > "$OUT"; exit 0' TERM; echo started > "$OUT"; while :; do sleep 0.05; done`)
	w.stateFile = filepath.Join(t.TempDir(), "state")
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- w.watch(ctx) }()
	for i := 0; i < 200 && read(t, out) == ""; i++ {
		time.Sleep(50 * time.Millisecond)
	}
	cancel()
	select {
	case err := <-done:
		must(t, err)
	case <-time.After(10 * time.Second):
		t.Fatal("did not stop")
	}
	if got := read(t, out); got != "stopped\n" {
		t.Fatalf("got %q", got)
	}
	if recorded, _ := utils.ReadState(w.stateFile); recorded != "" {
		t.Fatalf("interrupted run recorded as applied: %q", recorded)
	}
}

func TestDelayBacksOff(t *testing.T) {
	w := &watcher{interval: time.Minute}
	for failures, want := range map[int]time.Duration{0: time.Minute, 1: time.Minute, 2: 2 * time.Minute, 9: maxBackoff, 99: maxBackoff} {
		w.failures = failures
		if got := w.delay(); got != want {
			t.Errorf("failures %d: got %s, want %s", failures, got, want)
		}
	}
	w.interval, w.failures = time.Hour, 5
	if got := w.delay(); got != time.Hour {
		t.Errorf("got %s", got)
	}
}
