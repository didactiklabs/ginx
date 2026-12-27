package utils

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/config"
	"github.com/go-git/go-git/v5/plumbing"
)

const remoteName = "origin"

var ErrBranchNotFound = errors.New("branch not found on remote")

func RedactURL(source string) string {
	u, err := url.Parse(source)
	if err != nil {
		if at := strings.LastIndex(source, "@"); at >= 0 {
			return "***" + source[at:]
		}
		return source
	}
	if u.User == nil || u.Scheme == "" || u.Scheme == "ssh" {
		return source
	}
	u.User = url.User("***")
	return u.String()
}

func RedactError(err error, source string) error {
	if err == nil {
		return nil
	}
	message := strings.ReplaceAll(err.Error(), source, RedactURL(source))
	if u, parseErr := url.Parse(source); parseErr == nil && u.User != nil {
		if password, ok := u.User.Password(); ok && password != "" {
			message = strings.ReplaceAll(message, password, "***")
		}
		if u.Scheme != "ssh" && u.User.Username() != "" {
			message = strings.ReplaceAll(message, u.User.String()+"@", "***@")
		}
	}
	return errors.New(message)
}

func CloneRepo(ctx context.Context, source, branch, dir string, timeout time.Duration) (*git.Repository, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return git.PlainCloneContext(ctx, dir, false, &git.CloneOptions{
		URL:               source,
		RemoteName:        remoteName,
		RecurseSubmodules: git.DefaultSubmoduleRecursionDepth,
		ReferenceName:     plumbing.NewBranchReferenceName(branch),
		SingleBranch:      true,
	})
}

func SyncRepo(ctx context.Context, r *git.Repository, branch string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	tracking := plumbing.NewRemoteReferenceName(remoteName, branch)
	refSpec := config.RefSpec(fmt.Sprintf("+%s:%s", plumbing.NewBranchReferenceName(branch), tracking))
	err := r.FetchContext(ctx, &git.FetchOptions{
		RemoteName: remoteName,
		RefSpecs:   []config.RefSpec{refSpec},
		Force:      true,
	})
	if err != nil && !errors.Is(err, git.NoErrAlreadyUpToDate) {
		return "", fmt.Errorf("fetch: %w", err)
	}

	ref, err := r.Reference(tracking, true)
	if err != nil {
		return "", fmt.Errorf("resolve %s: %w", tracking, err)
	}
	w, err := r.Worktree()
	if err != nil {
		return "", err
	}
	if err := w.Reset(&git.ResetOptions{Commit: ref.Hash(), Mode: git.HardReset}); err != nil {
		return "", fmt.Errorf("reset to %s: %w", ref.Hash(), err)
	}
	submodules, err := w.Submodules()
	if err != nil {
		return "", fmt.Errorf("list submodules: %w", err)
	}
	err = submodules.UpdateContext(ctx, &git.SubmoduleUpdateOptions{
		Init:              true,
		RecurseSubmodules: git.DefaultSubmoduleRecursionDepth,
	})
	if err != nil {
		return "", fmt.Errorf("update submodules: %w", err)
	}
	return ref.Hash().String(), nil
}

func GetLatestRemoteCommit(ctx context.Context, r *git.Repository, branch string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	rem, err := r.Remote(remoteName)
	if err != nil {
		return "", err
	}
	refs, err := rem.ListContext(ctx, &git.ListOptions{PeelingOption: git.IgnorePeeled})
	if err != nil {
		return "", err
	}
	target := plumbing.NewBranchReferenceName(branch)
	for _, ref := range refs {
		if ref.Name() == target {
			return ref.Hash().String(), nil
		}
	}
	return "", fmt.Errorf("%w: %s", ErrBranchNotFound, branch)
}

func GetLatestLocalCommit(r *git.Repository) (string, error) {
	ref, err := r.Head()
	if err != nil {
		return "", err
	}
	return ref.Hash().String(), nil
}
