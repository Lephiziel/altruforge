package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/Lephiziel/altruforge/internal/coordinator"
	"github.com/spf13/cobra"
)

// Execute runs the bootstrap command with explicit output destinations.
func Execute(args []string, stdout, stderr io.Writer) error {
	if stdout == nil || stderr == nil {
		return errors.New("output writers must not be nil")
	}

	var helpErr error
	root := &cobra.Command{
		Use:           "altruforge",
		Short:         "Maintainer-governed AI contributions (bootstrap)",
		SilenceErrors: true,
		SilenceUsage:  true,
		Args:          cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return cmd.Help()
		},
	}
	root.SetOut(stdout)
	root.SetErr(stderr)
	root.AddCommand(&cobra.Command{
		Use:   "coordinator",
		Short: "Handle a trusted GitHub coordinator event",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			eventPath := os.Getenv("GITHUB_EVENT_PATH")
			repo := os.Getenv("GITHUB_REPOSITORY")
			token := os.Getenv("ALTRUFORGE_TOKEN")
			if eventPath == "" || repo == "" || token == "" {
				return errors.New("GITHUB_EVENT_PATH, GITHUB_REPOSITORY, and ALTRUFORGE_TOKEN are required")
			}
			ctx := cmd.Context()
			switch os.Getenv("GITHUB_EVENT_NAME") {
			case "issue_comment":
				base := os.Getenv("GITHUB_SHA")
				projectDir := os.Getenv("ALTRUFORGE_PROJECT_DIR")
				if projectDir == "" {
					projectDir = filepath.Join(".", "project")
				}
				return coordinator.ProcessIssueComment(ctx, eventPath, repo, projectDir, base, token)
			case "pull_request_target":
				return coordinator.ProcessPullRequestClosed(ctx, eventPath, repo, token)
			default:
				return fmt.Errorf("unsupported GitHub event %q", os.Getenv("GITHUB_EVENT_NAME"))
			}
		},
	})
	root.SetArgs(args)
	// Cobra's HelpFunc has no error return. Preserve its writer failure and
	// return it from Execute, including when Cobra handles the help flag.
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		_, err := fmt.Fprint(cmd.OutOrStdout(), cmd.Short+"\n\n"+cmd.UsageString())
		helpErr = errors.Join(helpErr, err)
	})
	return errors.Join(root.Execute(), helpErr)
}
