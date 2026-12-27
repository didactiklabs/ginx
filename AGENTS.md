# AGENTS.md

## Project Overview

**ginx** is a lightweight Go CLI tool that monitors remote Git repositories for changes and executes custom commands when updates are detected. Built for automating deployments, tasks, and workflows.

- **Module:** `github.com/didactiklabs/ginx`
- **Go version:** see `go.mod`
- **License:** MIT

## Tech Stack

| Component | Technology |
|---|---|
| Language | Go (version in `go.mod`) |
| CLI framework | `github.com/spf13/cobra` |
| Git operations | `github.com/go-git/go-git/v5` |
| Logging | `go.uber.org/zap` |
| Release/Build | GoReleaser v2 |
| CI/CD | GitHub Actions |
| Linting | gofumpt + golines (max 140 chars) |

## Directory Structure

```
.
├── main.go                       # Entry point
├── go.mod / go.sum               # Go module files
├── cmd/
│   ├── root.go                   # Cobra CLI command definitions
│   └── watcher.go                # Clone, poll, run and retry loop
├── internal/
│   └── utils/
│       ├── command.go            # Runs the command (timeout, SIGTERM)
│       ├── git.go                # Git clone, sync, commit checking, URL redaction
│       ├── state.go              # Last applied commit on disk
│       └── zap.go                # Logger initialization
├── scripts/
│   └── gen_doc.go                # CLI doc generator
├── docs/
│   └── ginx.md                   # Auto-generated CLI docs
├── public/
│   └── ginx.png                  # Project logo
└── .github/
    ├── workflows/
    │   ├── linting.yaml          # Lint on PRs
    │   ├── unittest.yaml         # Tests on push/PR to main
    │   ├── build.yaml            # GoReleaser dry run on PRs
    │   └── release.yaml          # GoReleaser release on tag push
    ├── dependabot.yml
    └── release.yml
```

## Commands

```bash
# Build
go build -o ginx ./

# Run
go run ./ --source <repo-url> -b <branch> -n <interval> -- <command>

# Test
go test -coverprofile=coverage.out ./...

# Lint (must pass CI)
gofumpt -d .
golines --max-len=140 . --dry-run

# Generate CLI docs
go run ./scripts/gen_doc.go

# GoReleaser dry run
goreleaser release --snapshot
```

## Code Conventions

- **Formatting:** `gofumpt` (stricter than gofmt), max line length 140 via `golines`
- **Package layout:** `main.go` at root, cobra commands in `cmd/`, shared utilities in `internal/utils/`
- **Naming:** Flag vars use camelCase with `Flag` suffix (e.g., `sourceFlag`). Exported types/funcs use PascalCase.
- **Error handling:** Return errors up to `Execute`; never call `Logger.Fatal` or `os.Exit` elsewhere, it skips the temp dir cleanup. Pass git errors through `utils.RedactError`, they can contain the source URL and its credentials.
- **Logging:** Structured JSON via zap. Levels: debug, info, error. Set via `--log-level` flag.
- **No comments** in code unless explicitly requested.
- **No emojis** in code or docs unless explicitly requested.

## Branch & Commit Conventions

- **Branches:** `feat/<description>`, `fix/<description>`, `chore/<description>`
- **Commits:** Emoji-prefixed format, e.g., `feat : description`, `fix : description`, `chore : description`

## Architecture Notes

1. **Flow:** clone into a temp dir, then each interval compare the remote branch with the last *applied* commit; if they differ, hard-reset the checkout to the remote (force pushes included) and run the command with `GINX_COMMIT` set.
2. **A commit counts as applied only when the command succeeded.** Until then it is retried, with a delay that doubles up to 10 minutes. Network errors are retried the same way; ginx only exits on its own with `--exit-on-fail`, `--now` or bad flags.
3. **`--state-file`** keeps the last applied commit across restarts. Without it, a restarted ginx takes the current commit as applied and only runs on the next one. With it and no file yet, the command runs once at start.
4. **Shutdown:** SIGINT/SIGTERM stops the wait at once and sends SIGTERM to a running command, killed after 30 seconds.
5. **`--now`** exits with the command's exit code.
6. **Version injection:** `cmd.version` set via ldflags at build time by GoReleaser.

## Tests

`cmd/watcher_test.go` runs the loop against real local repositories, so `git` and `sh` must be on PATH.
