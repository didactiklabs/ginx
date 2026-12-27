## ginx

ginx

### Synopsis

Ginx is a cli tool that watch a remote repository and run an arbitrary command on changes/updates.

```
ginx [flags] -- <command>
```

### Options

```
  -b, --branch string              branch to watch (default "main")
      --command-timeout duration   time limit for the command (0 for none)
      --exit-on-fail               exit when the command fails instead of retrying it
  -h, --help                       help for ginx
  -n, --interval int               interval in seconds to poll the remote repo (default 30)
  -l, --log-level string           override log level (debug, info, error) (default "info")
      --network-timeout duration   time limit for each git network operation (default 5m0s)
      --now                        run the command on the targeted branch now
  -s, --source string              git repository to watch
      --state-file string          file that keeps the last commit applied successfully, so a commit missed or failed before a restart is applied
  -v, --version                    display version information
```

