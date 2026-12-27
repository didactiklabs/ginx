package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/go-git/go-git/v5"
	"go.uber.org/zap"

	"github.com/didactiklabs/ginx/internal/utils"
)

const maxBackoff = 10 * time.Minute

type watcher struct {
	source         string
	branch         string
	root           string
	command        []string
	interval       time.Duration
	networkTimeout time.Duration
	commandTimeout time.Duration
	stateFile      string
	exitOnFail     bool

	repo     *git.Repository
	dir      string
	applied  string
	failures int
}

func (w *watcher) clone(ctx context.Context) error {
	dir, err := os.MkdirTemp(w.root, "checkout-*")
	if err != nil {
		return err
	}
	utils.Logger.Info("Cloning repository.", zap.String("url", utils.RedactURL(w.source)), zap.String("branch", w.branch))
	repo, err := utils.CloneRepo(ctx, w.source, w.branch, dir, w.networkTimeout)
	if err != nil {
		_ = os.RemoveAll(dir)
		return fmt.Errorf("clone: %w", utils.RedactError(err, w.source))
	}
	previous := w.dir
	w.repo, w.dir = repo, dir
	if previous != "" {
		_ = os.RemoveAll(previous)
	}
	return nil
}

func (w *watcher) execute(ctx context.Context, commit string) error {
	if len(w.command) == 0 {
		return nil
	}
	utils.Logger.Info(
		"Running command.",
		zap.String("command", w.command[0]),
		zap.Strings("args", w.command[1:]),
		zap.String("commit", commit),
	)
	return utils.RunCommand(ctx, w.dir, commit, w.commandTimeout, w.command[0], w.command[1:]...)
}

func (w *watcher) runOnce(ctx context.Context) error {
	if err := w.clone(ctx); err != nil {
		return err
	}
	commit, err := utils.GetLatestLocalCommit(w.repo)
	if err != nil {
		return err
	}
	if err := w.execute(ctx, commit); err != nil {
		return commandError{err}
	}
	return w.record(commit)
}

func (w *watcher) record(commit string) error {
	w.applied = commit
	if w.stateFile == "" {
		return nil
	}
	if err := utils.WriteState(w.stateFile, commit); err != nil {
		return fmt.Errorf("write state file: %w", err)
	}
	return nil
}

func (w *watcher) start(ctx context.Context) error {
	if err := w.clone(ctx); err != nil {
		return err
	}
	if w.stateFile != "" {
		applied, err := utils.ReadState(w.stateFile)
		if err != nil {
			return fmt.Errorf("read state file: %w", err)
		}
		w.applied = applied
		return nil
	}
	commit, err := utils.GetLatestLocalCommit(w.repo)
	if err != nil {
		return err
	}
	w.applied = commit
	return nil
}

func (w *watcher) check(ctx context.Context) error {
	if w.repo == nil {
		if err := w.start(ctx); err != nil {
			return err
		}
	}
	remote, err := utils.GetLatestRemoteCommit(ctx, w.repo, w.branch, w.networkTimeout)
	if err != nil {
		return fmt.Errorf("check remote: %w", utils.RedactError(err, w.source))
	}
	if remote == w.applied {
		utils.Logger.Debug("No changes detected.", zap.String("commit", remote))
		return nil
	}

	utils.Logger.Info(
		"Detected remote changes.",
		zap.String("url", utils.RedactURL(w.source)),
		zap.String("branch", w.branch),
		zap.String("from", w.applied),
		zap.String("to", remote),
	)
	commit, err := utils.SyncRepo(ctx, w.repo, w.branch, w.networkTimeout)
	if err != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		utils.Logger.Warn("Failed to update checkout, recloning.", zap.Error(utils.RedactError(err, w.source)))
		if err := w.clone(ctx); err != nil {
			return err
		}
		if commit, err = utils.GetLatestLocalCommit(w.repo); err != nil {
			return err
		}
	}
	if err := w.execute(ctx, commit); err != nil {
		return commandError{err}
	}
	utils.Logger.Info("Applied commit.", zap.String("commit", commit))
	return w.record(commit)
}

func (w *watcher) delay() time.Duration {
	delay := w.interval
	for i := 1; i < w.failures && delay < maxBackoff; i++ {
		delay *= 2
	}
	return max(w.interval, min(delay, maxBackoff))
}

func (w *watcher) watch(ctx context.Context) error {
	for {
		err := w.check(ctx)
		if ctx.Err() != nil {
			utils.Logger.Info("Shutdown signal received, exiting.")
			return nil
		}
		if err == nil {
			w.failures = 0
		} else {
			w.failures++
			var failed commandError
			if w.exitOnFail && errors.As(err, &failed) {
				return err
			}
			utils.Logger.Error(
				"Check failed, retrying.",
				zap.Error(err),
				zap.Int("failures", w.failures),
				zap.Duration("retryIn", w.delay()),
			)
		}
		select {
		case <-ctx.Done():
			utils.Logger.Info("Shutdown signal received, exiting.")
			return nil
		case <-time.After(w.delay()):
		}
	}
}

type commandError struct{ err error }

func (e commandError) Error() string { return "command failed: " + e.err.Error() }

func (e commandError) Unwrap() error { return e.err }

func newRoot(source string) (string, error) {
	name := filepath.Base(filepath.Clean(utils.RedactURL(source)))
	return os.MkdirTemp("", fmt.Sprintf("ginx-%s-*", sanitize(name)))
}

func sanitize(name string) string {
	out := []rune{}
	for _, r := range name {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '.' {
			out = append(out, r)
		}
	}
	return string(out)
}
