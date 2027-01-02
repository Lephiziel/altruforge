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
	return ExecuteContext(context.Background(), args, stdout, stderr)
}

func ExecuteContext(ctx context.Context, args []string, stdout, stderr io.Writer) error {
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
	root.SetContext(ctx)
	root.SetHelpFunc(func(cmd *cobra.Command, _ []string) {
		_, err := fmt.Fprint(cmd.OutOrStdout(), cmd.Short+"\n\n"+cmd.UsageString())
		helpErr = errors.Join(helpErr, err)
	})
	root.AddCommand(newDoctorCommand(), newInitCommand(), newValidateCommand(), newCheckCommand(),
		newAuthCommand(), newProjectsCommand(), newRunCommand(), newLocalRunCommand(), newLocalResumeCommand(), newPreviewCommand(), newStatusCommand(),
		newReviewPublicationCommand(), newRecoverPublicationCommand(), newSubmitPublicationCommand(), newCancelPublicationCommand(),
		newResumeCommand(), newStopCommand(), newCoordinatorCommand())
	for _, command := range root.Commands() {
		wrapJSONErrors(command)
	}
	root.SetArgs(args)
	executed, err := root.ExecuteC()
	if err != nil && !invoked && (executed == nil || !executed.Flags().Changed("help")) {
		err = exitError{code: 2, err: err}
		if executed != nil && jsonEnabled(executed) {
			err = errors.Join(err, writeJSONError(executed, err))
		}
	}
	return errors.Join(err, helpErr)
}

func wrapJSONErrors(command *cobra.Command) {
	if command.RunE != nil {
		run := command.RunE
		command.RunE = func(cmd *cobra.Command, args []string) error {
			err := run(cmd, args)
			if err == nil || !jsonEnabled(cmd) {
				return err
			}
			var reported interface{ jsonReportWritten() bool }
			if errors.As(err, &reported) && reported.jsonReportWritten() {
				return err
			}
			var coded exitError
			code := ExitCode(err)
			details := any(nil)
			if errors.As(err, &coded) {
				details = coded.details
			}
			return errors.Join(err, writeJSONError(cmd, err, code, details))
		}
	}
	for _, child := range command.Commands() {
		wrapJSONErrors(child)
	}
}

func writeJSONError(cmd *cobra.Command, err error, provided ...any) error {
	code := ExitCode(err)
	var details any
	if len(provided) > 0 {
		if n, ok := provided[0].(int); ok {
			code = n
		}
	}
	if len(provided) > 1 {
		details = provided[1]
	} else {
		var coded exitError
		if errors.As(err, &coded) {
			details = coded.details
		}
	}
	payload := map[string]any{"schema_version": "0.1", "error": map[string]any{"code": code, "message": err.Error()}}
	if details != nil {
		payload["details"] = details
	}
	return output(cmd, true, payload, "")
}

func jsonEnabled(command *cobra.Command) bool {
	flag := command.Flags().Lookup("json")
	if flag == nil {
		flag = command.InheritedFlags().Lookup("json")
	}
	if flag == nil {
		return false
	}
	value, err := command.Flags().GetBool("json")
	if err != nil {
		value, err = command.InheritedFlags().GetBool("json")
	}
	return err == nil && value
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
