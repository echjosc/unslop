// Command unslop adds the unslop harness to a repo.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"runtime/debug"
	"strings"

	"charm.land/fang/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/colorprofile"
	"github.com/spf13/cobra"

	"github.com/echjosc/unslop"
	"github.com/echjosc/unslop/internal/browse"
	"github.com/echjosc/unslop/internal/install"
)

// version is set at release time: -ldflags "-X main.version=v0.2.0".
var version = "dev"

func main() {
	if err := execute(context.Background(), os.Args[1:], os.Stdout, os.Stderr); err != nil {
		var exit *browse.ExitError
		if errors.As(err, &exit) {
			os.Exit(exit.Code)
		}
		os.Exit(1)
	}
}

func execute(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	// Downsample colors to what the writer supports: full color in a terminal,
	// plain text when piped, redirected, or when NO_COLOR is set.
	stdout = colorprofile.NewWriter(stdout, os.Environ())
	root := newRoot(stdout)
	root.SetArgs(args)
	root.SetOut(stdout)
	root.SetErr(stderr)
	return fang.Execute(ctx, root, fang.WithVersion(currentVersion()))
}

func newRoot(stdout io.Writer) *cobra.Command {
	root := &cobra.Command{
		Use:   "unslop",
		Short: "A harness and method for coding agents",
		Long: "unslop adds a harness to a repo: rules agents follow, gates they can't skip,\n" +
			"verification skills, and Spec Kit for planning. The method is in METHOD.md.",
	}
	root.AddCommand(newInit(stdout), newBrowse(stdout), newVersion(stdout))
	return root
}

func newInit(stdout io.Writer) *cobra.Command {
	var dryRun, noSpecKit, noTools, lite bool
	var stackName string
	cmd := &cobra.Command{
		Use:   "init [dir]",
		Short: "Add the harness to a repo",
		Long: "Writes the harness into dir (default: the current directory), runs\n" +
			"'mise install' when it created mise.toml, and sets up Spec Kit.\n\n" +
			"It never overwrites: if a file exists and differs, the new version is\n" +
			"written next to it as <file>.unslop-new for you to merge.",
		Example: "  unslop init --dry-run\n  unslop init\n  unslop init ../my-repo --no-speckit\n" +
			"  unslop init --lite\n  unslop init --stack tanstack-start-cloudflare",
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := "."
			if len(args) == 1 {
				target = args[0]
			}
			var stack fs.FS
			if stackName != "" {
				var err error
				if stack, err = unslop.Stack(stackName); err != nil {
					return err
				}
			}
			_, err := install.Run(install.Options{
				Target:       target,
				DryRun:       dryRun,
				Lite:         lite,
				SpecKit:      !noSpecKit,
				Tools:        !noTools,
				Version:      currentVersion(),
				Template:     unslop.Template(),
				Stack:        stack,
				StackName:    stackName,
				Constitution: unslop.Constitution,
				Out:          stdout,
				Styles:       styles(),
			})
			return err
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change, write nothing")
	cmd.Flags().BoolVar(&noSpecKit, "no-speckit", false, "skip Spec Kit (for tiny repos that won't plan features)")
	cmd.Flags().BoolVar(&noTools, "no-tools", false, "don't run 'mise install' after writing mise.toml")
	cmd.Flags().BoolVar(&lite, "lite", false, "install only AGENTS.md, CLAUDE.md, the Justfile, the Stop hook, devserver.sh, scratch.sh and browser.sh (implies --no-speckit)")
	cmd.Flags().StringVar(&stackName, "stack", "", "write a Justfile with working recipes for a stack: "+strings.Join(unslop.StackNames(), ", "))
	return cmd
}

func newBrowse(stdout io.Writer) *cobra.Command {
	browseCmd := &cobra.Command{
		Use:   "browse",
		Short: "Check pages of the local dev server in headless Chrome",
		Long: "Runs a scenario against the local dev server in headless Chrome and keeps\n" +
			"the evidence. Agents run it through .claude/skills/unslop-verify/bin/browser.sh.",
	}
	var serverURL string
	run := &cobra.Command{
		Use:   "run --url URL SCENARIO.json",
		Short: "Run a scenario at each viewport and save the evidence",
		Long: "Opens each viewport in a fresh browser context, runs the steps, and saves\n" +
			"run.json, page.txt and screenshots in <git common dir>/unslop-evidence/<run-id>/.\n" +
			"At phone width it fails a page with no viewport meta tag or with sideways scroll.\n\n" +
			"Chrome comes from UNSLOP_CHROME or the usual install locations; it's never downloaded.\n\n" +
			"Exit codes: 0 passed, 1 a step or check failed, 2 bad arguments or scenario,\n" +
			"3 something it needs is missing (Chrome, git, the dev server).",
		Example: "  unslop browse run --url http://localhost:5173 .tmp/scratch/check/scenario.json",
		Args: func(_ *cobra.Command, args []string) error {
			if len(args) != 1 {
				return &browse.ExitError{Code: browse.ExitUsage, Err: fmt.Errorf("run takes one scenario file, got %d arguments", len(args))}
			}
			return nil
		},
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			_, err = browse.Run(cmd.Context(), browse.Options{
				Dir:      dir,
				URL:      serverURL,
				Scenario: args[0],
				Chrome:   os.Getenv("UNSLOP_CHROME"),
				Version:  currentVersion(),
				Out:      stdout,
			})
			return err
		},
	}
	run.Flags().StringVar(&serverURL, "url", "", "the dev server's URL, as devserver.sh start prints it (localhost only)")
	run.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &browse.ExitError{Code: browse.ExitUsage, Err: err}
	})
	browseCmd.AddCommand(run)
	return browseCmd
}

func newVersion(stdout io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "Print the version",
		Args:  cobra.NoArgs,
		Run: func(*cobra.Command, []string) {
			fmt.Fprintln(stdout, "unslop", currentVersion())
		},
	}
}

// styles colors the init output. The install package itself prints plain text
// unless given these, which keeps its tests simple.
func styles() install.Styles {
	return install.Styles{
		Add:     lipgloss.NewStyle().Foreground(lipgloss.Green).Render,
		Same:    lipgloss.NewStyle().Faint(true).Render,
		Merge:   lipgloss.NewStyle().Foreground(lipgloss.Yellow).Bold(true).Render,
		Step:    lipgloss.NewStyle().Foreground(lipgloss.Blue).Bold(true).Render,
		Warn:    lipgloss.NewStyle().Foreground(lipgloss.Yellow).Render,
		Heading: lipgloss.NewStyle().Bold(true).Render,
	}
}

// currentVersion prefers the release version, then the module version that
// `go install ...@v0.2.0` records, then "dev".
func currentVersion() string {
	if version != "dev" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return version
}
