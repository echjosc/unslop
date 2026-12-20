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
	root.AddCommand(newInit(stdout), newUpdate(stdout), newBrowse(stdout), newVersion(stdout))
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
			"written next to it as <file>.unslop-new for you to merge. In a repo unslop\n" +
			"already installed (it has .unslop.json), it stops: run unslop update instead.",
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

func newUpdate(stdout io.Writer) *cobra.Command {
	var dryRun, force bool
	cmd := &cobra.Command{
		Use:   "update [dir]",
		Short: "Upgrade the harness in a repo to this version",
		Long: "Upgrades the harness in dir (default: the current directory), which unslop init\n" +
			"installed. It replaces unslop's files, merges its entries into .claude/settings.json\n" +
			"and mise.toml, and leaves files you edited alone. It keeps the stack, lite and\n" +
			"Spec Kit settings in .unslop.json.\n\n" +
			"If you edited one of unslop's own files, update changes nothing: it writes the new\n" +
			"version next to it as <file>.unslop-new and exits 1. It also refuses when a file\n" +
			"it would write has uncommitted changes, so git diff shows exactly what it did.\n\n" +
			"A repo installed by unslop v0.3.0 or earlier is migrated once: AGENTS.md gets\n" +
			"the unslop markers with your text outside them, and the Justfile imports\n" +
			".unslop/recipes.just, keeping only your own recipes. --dry-run shows both files.",
		Example: "  unslop update --dry-run\n  unslop update\n  unslop update --force",
		Args:    cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			target := "."
			if len(args) == 1 {
				target = args[0]
			}
			_, err := install.Update(install.UpdateOptions{
				Target:       target,
				DryRun:       dryRun,
				Force:        force,
				Version:      currentVersion(),
				Template:     unslop.Template(),
				Stack:        unslop.Stack,
				Constitution: unslop.Constitution,
				Legacy:       unslop.Legacy(),
				Out:          stdout,
				Styles:       styles(),
			})
			return err
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "show what would change, write nothing")
	cmd.Flags().BoolVar(&force, "force", false, "replace unslop's files and AGENTS.md block even if you edited them")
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
		Long: "Opens each viewport in a Chrome of its own, runs the steps, and saves\n" +
			"run.json, page.txt and screenshots in <git common dir>/unslop-evidence/<run-id>/.\n" +
			"After each page load, steps wait until the network is quiet and the page idle,\n" +
			"so a server-rendered page's JavaScript has taken over before a fill or click.\n" +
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

	show := &cobra.Command{
		Use:   "show RUN-ID",
		Short: "Print a stored run's summary, steps, checks and hashes",
		Long: "Prints what run printed for a stored run, from its run.json, and hashes the\n" +
			"evidence files again: a file that no longer matches its hash is CHANGED.\n\n" +
			"Exit codes: 0 the run passed and its files match, 1 the run failed or a file\n" +
			"changed, 2 bad arguments or no such run, 3 not in a git repository.",
		Example: "  unslop browse show 20261219-213356-a1b2c3",
		Args:    exactlyOneRunID,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			return browse.Show(dir, args[0], stdout)
		},
	}

	var rerunURL string
	rerun := &cobra.Command{
		Use:   "rerun --url URL RUN-ID",
		Short: "Run a stored run's scenario again, as a new run",
		Long: "Reads the scenario from a stored run's run.json and runs it against URL, as\n" +
			"run does. The new run's run.json records rerun_of.\n\n" +
			"Exit codes: as for run; 2 also when there's no such run.",
		Example: "  unslop browse rerun --url http://localhost:5173 20261219-213356-a1b2c3",
		Args:    exactlyOneRunID,
		RunE: func(cmd *cobra.Command, args []string) error {
			dir, err := os.Getwd()
			if err != nil {
				return err
			}
			_, err = browse.Rerun(cmd.Context(), args[0], browse.Options{
				Dir:     dir,
				URL:     rerunURL,
				Chrome:  os.Getenv("UNSLOP_CHROME"),
				Version: currentVersion(),
				Out:     stdout,
			})
			return err
		},
	}
	rerun.Flags().StringVar(&rerunURL, "url", "", "the dev server's URL, as devserver.sh start prints it (localhost only)")

	for _, sub := range []*cobra.Command{run, show, rerun} {
		sub.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
			return &browse.ExitError{Code: browse.ExitUsage, Err: err}
		})
		browseCmd.AddCommand(sub)
	}
	return browseCmd
}

func exactlyOneRunID(_ *cobra.Command, args []string) error {
	if len(args) != 1 {
		return &browse.ExitError{Code: browse.ExitUsage, Err: fmt.Errorf("give one run id, as browse run printed it; got %d arguments", len(args))}
	}
	return nil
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
