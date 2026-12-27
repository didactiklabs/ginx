package cmd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"

	"github.com/didactiklabs/ginx/internal/utils"
)

var (
	versionFlag        bool
	nowFlag            bool
	exitFailFlag       bool
	version            string
	logLevelFlag       string
	sourceFlag         string
	branchFlag         string
	stateFileFlag      string
	pollIntervalFlag   int
	networkTimeoutFlag time.Duration
	commandTimeoutFlag time.Duration
)

var RootCmd = &cobra.Command{
	Use:               "ginx [flags] -- <command>",
	Short:             "ginx",
	Long:              `Ginx is a cli tool that watch a remote repository and run an arbitrary command on changes/updates.`,
	Args:              cobra.ArbitraryArgs,
	SilenceUsage:      true,
	SilenceErrors:     true,
	DisableAutoGenTag: true,
	RunE:              run,
}

func run(cmd *cobra.Command, args []string) error {
	if versionFlag {
		fmt.Printf("%s", version)
		return nil
	}
	if err := initConfig(); err != nil {
		return err
	}
	defer utils.SyncLogger()
	if err := validate(); err != nil {
		return err
	}
	if strings.HasPrefix(sourceFlag, "http://") || strings.HasPrefix(sourceFlag, "git://") {
		utils.Logger.Warn("The source is not encrypted or authenticated: anyone on the network path can change what runs here.")
	}

	ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	root, err := newRoot(sourceFlag)
	if err != nil {
		return fmt.Errorf("create temporary directory: %w", err)
	}
	defer os.RemoveAll(root)

	w := &watcher{
		source:         sourceFlag,
		branch:         branchFlag,
		root:           root,
		command:        args,
		interval:       time.Duration(pollIntervalFlag) * time.Second,
		networkTimeout: networkTimeoutFlag,
		commandTimeout: commandTimeoutFlag,
		stateFile:      stateFileFlag,
		exitOnFail:     exitFailFlag,
	}
	if nowFlag {
		return w.runOnce(ctx)
	}
	return w.watch(ctx)
}

func validate() error {
	switch {
	case sourceFlag == "":
		return errors.New("--source is required")
	case branchFlag == "":
		return errors.New("--branch must not be empty")
	case pollIntervalFlag < 1:
		return errors.New("--interval must be at least 1 second")
	case networkTimeoutFlag <= 0:
		return errors.New("--network-timeout must be positive")
	case commandTimeoutFlag < 0:
		return errors.New("--command-timeout must not be negative")
	}
	return nil
}

func initConfig() error {
	levels := map[string]zapcore.Level{
		"debug": zapcore.DebugLevel,
		"info":  zapcore.InfoLevel,
		"error": zapcore.ErrorLevel,
	}
	level, ok := levels[logLevelFlag]
	if !ok {
		return fmt.Errorf("unknown log level %q (debug, info, error)", logLevelFlag)
	}
	utils.InitializeLogger(level)
	return nil
}

func exitCode(err error) int {
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() > 0 {
		return exit.ExitCode()
	}
	return 1
}

func Execute() {
	if err := RootCmd.ExecuteContext(context.Background()); err != nil {
		utils.Logger.Error("ginx failed.", zap.Error(err))
		fmt.Fprintln(os.Stderr, "ginx:", err)
		os.Exit(exitCode(err))
	}
}

func init() {
	RootCmd.Flags().BoolVarP(&versionFlag, "version", "v", false, "display version information")
	RootCmd.Flags().BoolVar(&nowFlag, "now", false, "run the command on the targeted branch now")
	RootCmd.Flags().BoolVar(&exitFailFlag, "exit-on-fail", false, "exit when the command fails instead of retrying it")
	RootCmd.Flags().StringVar(
		&stateFileFlag, "state-file", "",
		"file that keeps the last commit applied successfully, so a commit missed or failed before a restart is applied",
	)
	RootCmd.Flags().DurationVar(&networkTimeoutFlag, "network-timeout", 5*time.Minute, "time limit for each git network operation")
	RootCmd.Flags().DurationVar(&commandTimeoutFlag, "command-timeout", 0, "time limit for the command (0 for none)")
	RootCmd.PersistentFlags().StringVarP(&logLevelFlag, "log-level", "l", "info", "override log level (debug, info, error)")
	RootCmd.PersistentFlags().StringVarP(&sourceFlag, "source", "s", "", "git repository to watch")
	RootCmd.PersistentFlags().StringVarP(&branchFlag, "branch", "b", "main", "branch to watch")
	RootCmd.PersistentFlags().IntVarP(&pollIntervalFlag, "interval", "n", 30, "interval in seconds to poll the remote repo")
}
