package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/spf13/cobra"
)

// Execute runs the public command tree with explicit output destinations.
func Execute(args []string, stdout, stderr io.Writer) error {
	if stdout == nil || stderr == nil {
		return errors.New("output writers must not be nil")
	}
	var helpErr error
	invoked := false
	root := &cobra.Command{
		Use: "altruforge", Short: "Maintainer-governed AI contributions",
		SilenceErrors: true, SilenceUsage: true, Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	root.PersistentPreRunE = func(*cobra.Command, []string) error { invoked = true; return nil }
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		_, err := fmt.Fprint(cmd.OutOrStdout(), cmd.Short+"\n\n"+cmd.UsageString())
		helpErr = errors.Join(helpErr, err)
	})
	root.AddCommand(newDoctorCommand(), newInitCommand(), newValidateCommand(),
		newAuthCommand(), newProjectsCommand(), newRunCommand(), newStatusCommand(),
		newResumeCommand(), newStopCommand(), newCoordinatorCommand())
	root.SetArgs(args)
	err := root.Execute()
	if err != nil && !invoked {
		err = exitError{code: 2, err: err}
	}
	return errors.Join(err, helpErr)
}

func newCoordinatorCommand() *cobra.Command {
	return &cobra.Command{
		Use: "coordinator", Short: "Handle a trusted GitHub coordinator event",
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			eventPath, repo, token := os.Getenv("GITHUB_EVENT_PATH"), os.Getenv("GITHUB_REPOSITORY"), os.Getenv("ALTRUFORGE_TOKEN")
			if eventPath == "" || repo == "" || token == "" {
				return errors.New("GITHUB_EVENT_PATH, GITHUB_REPOSITORY, and ALTRUFORGE_TOKEN are required")
			}
			switch os.Getenv("GITHUB_EVENT_NAME") {
			case "issue_comment":
				projectDir := os.Getenv("ALTRUFORGE_PROJECT_DIR")
				if projectDir == "" {
					projectDir = filepath.Join(".", "project")
				}
				return coordinator.ProcessIssueComment(cmd.Context(), eventPath, repo, projectDir, os.Getenv("GITHUB_SHA"), token)
			case "pull_request_target":
				return coordinator.ProcessPullRequestClosed(cmd.Context(), eventPath, repo, token)
			default:
				return fmt.Errorf("unsupported GitHub event %q", os.Getenv("GITHUB_EVENT_NAME"))
			}
		},
	}
}

// contextForCommand keeps command implementations testable without global state.
func contextForCommand(cmd *cobra.Command) context.Context { return cmd.Context() }
