// Package install adds the unslop harness to a directory.
//
// It never overwrites: a file that already exists and differs gets the new
// version written next to it as <file>.unslop-new for a human to merge. A
// repo unslop already installed is upgraded with Update instead.
package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Options control one install run.
type Options struct {
	Target       string    // directory to install into
	DryRun       bool      // report only, write nothing
	Lite         bool      // only the rules, Justfile and Stop hook; implies no Spec Kit and no tools
	SpecKit      bool      // set up Spec Kit and the unslop constitution
	Tools        bool      // run `mise install` when this run created mise.toml
	Version      string    // unslop version, recorded in .unslop.json
	Template     fs.FS     // harness files, rooted at the template folder
	Stack        fs.FS     // optional stack files: each replaces the template file at its path, or is added
	StackName    string    // the stack's name, recorded in .unslop.json
	Constitution string    // unslop constitution; TODO(RATIFICATION_DATE) is replaced
	Out          io.Writer // progress output
	Styles       Styles    // optional colors for Out; zero value prints plain text
	Now          func() time.Time
}

// A Style renders text for the terminal, for example in color.
type Style func(...string) string

// Styles color the progress output. Any nil Style prints text unchanged.
type Styles struct {
	Add, Same, Merge, Step, Warn, Heading Style
}

func (s Style) render(text string) string {
	if s == nil {
		return text
	}
	return s(text)
}

// Result summarizes what a run did, or would do in a dry run.
type Result struct {
	Added, Same, Merge int
	SpecKitSkipped     bool
}

// ManifestFile records which unslop version installed the harness.
const ManifestFile = ".unslop.json"

// Run installs the harness into opts.Target.
func Run(opts Options) (Result, error) {
	var res Result
	if opts.Now == nil {
		opts.Now = time.Now
	}
	if opts.Lite {
		opts.SpecKit = false
		opts.Tools = false // a lite install has no mise.toml
	}
	info, err := os.Stat(opts.Target)
	if err != nil || !info.IsDir() {
		return res, fmt.Errorf("target directory not found: %s", opts.Target)
	}
	target, err := filepath.Abs(opts.Target)
	if err != nil {
		return res, err
	}
	if _, err := os.Stat(filepath.Join(target, ManifestFile)); err == nil {
		return res, fmt.Errorf("unslop is already installed in %s (it has %s): run unslop update to upgrade it", target, ManifestFile)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return res, err
	}

	if opts.DryRun {
		fmt.Fprintf(opts.Out, "%s %s\n\n", opts.Styles.Heading.render("unslop: dry run for"), target+" (nothing will be written)")
	} else {
		fmt.Fprintf(opts.Out, "%s %s\n\n", opts.Styles.Heading.render("unslop: installing into"), target)
	}

	state := manifest{Files: map[string]string{}}
	miseToml, err := writeFiles(opts, target, &res, &state)
	if err != nil {
		return res, err
	}

	if opts.Tools {
		runTools(opts, target, miseToml)
	}
	if opts.SpecKit {
		if err := setupSpecKit(opts, target, &res, &state); err != nil {
			return res, err
		}
	}
	if !opts.DryRun {
		if err := writeManifest(opts, target, state); err != nil {
			return res, err
		}
	}

	printSummary(opts, res)
	return res, nil
}

// What happened to a template file: added, same (identical), or merge.
type action string

const (
	added  action = "add"
	same   action = "same"
	merged action = "merge"
)

// line prints one step of progress: a padded, styled label and a message.
func (opts Options) line(label string, style Style, msg string) {
	fmt.Fprintf(opts.Out, "  %s %s\n", style.render(fmt.Sprintf("%-7s", label)), msg)
}

// liteFiles are the only template files a lite install writes.
var liteFiles = map[string]bool{
	"AGENTS.md":                      true,
	"CLAUDE.md":                      true,
	"Justfile":                       true,
	".unslop/recipes.just":           true,
	".claude/settings.json":          true,
	".claude/hooks/check-on-stop.sh": true,
	".claude/skills/unslop-verify/bin/devserver.sh": true,
	".claude/skills/unslop-verify/bin/scratch.sh":   true,
	".claude/skills/unslop-verify/bin/browser.sh":   true,
	".claude/skills/unslop-verify/bin/serverfn.sh":  true,
	".claude/skills/unslop-verify/bin/serverfn.mjs": true,
}

// harnessFile is one file to install and the file system it comes from.
type harnessFile struct {
	rel    string
	source fs.FS
}

// harnessFiles lists the files to install, sorted by path: the template plus
// the stack, where a stack file replaces the template file at the same path.
// A lite install keeps only liteFiles.
func harnessFiles(opts Options) ([]harnessFile, error) {
	sources := map[string]fs.FS{}
	collect := func(fsys fs.FS) error {
		return fs.WalkDir(fsys, ".", func(rel string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			sources[rel] = fsys
			return nil
		})
	}
	if err := collect(opts.Template); err != nil {
		return nil, err
	}
	if opts.Stack != nil {
		if err := collect(opts.Stack); err != nil {
			return nil, err
		}
	}
	var files []harnessFile
	for rel, source := range sources {
		if opts.Lite && !liteFiles[rel] {
			continue
		}
		files = append(files, harnessFile{rel: rel, source: source})
	}
	slices.SortFunc(files, func(a, b harnessFile) int { return strings.Compare(a.rel, b.rel) })
	return files, nil
}

// writeFiles copies every harness file into target: add, same, or merge.
// Files it adds or finds identical are recorded in state. It reports what
// happened to mise.toml, which decides whether to run mise.
func writeFiles(opts Options, target string, res *Result, state *manifest) (action, error) {
	files, err := harnessFiles(opts)
	if err != nil {
		return "", err
	}
	var miseToml action
	for _, file := range files {
		rel := file.rel
		want, err := fs.ReadFile(file.source, rel)
		if err != nil {
			return "", err
		}
		if rel == "mise.toml" {
			var pinned bool
			if want, pinned = pinUnslop(want, opts.Version); !pinned {
				opts.line("unslop", opts.Styles.Warn, opts.Version+" is a development build, so mise.toml doesn't pin unslop. browser.sh needs it: mise use github:echjosc/unslop@<release>")
			}
		}
		dest := filepath.Join(target, filepath.FromSlash(rel))
		mode := fileMode(rel)

		have, err := os.ReadFile(dest)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			fmt.Fprintf(opts.Out, "  %s     %s\n", opts.Styles.Add.render("add"), rel)
			res.Added++
			if err := state.record(rel, want); err != nil {
				return "", err
			}
			if rel == "mise.toml" {
				miseToml = added
			}
			if !opts.DryRun {
				if err := writeFile(dest, want, mode); err != nil {
					return "", err
				}
			}
		case err != nil:
			return "", err
		case bytes.Equal(have, want):
			fmt.Fprintf(opts.Out, "  %s    %s\n", opts.Styles.Same.render("same"), opts.Styles.Same.render(rel))
			res.Same++
			if err := state.record(rel, want); err != nil {
				return "", err
			}
			if rel == "mise.toml" {
				miseToml = same
			}
			if !opts.DryRun && mode == 0o755 {
				if err := os.Chmod(dest, mode); err != nil { // keep scripts runnable
					return "", err
				}
			}
		default:
			fmt.Fprintf(opts.Out, "  %s   %s  (new version -> %s.unslop-new)\n", opts.Styles.Merge.render("merge"), rel, rel)
			res.Merge++
			if rel == "mise.toml" {
				miseToml = merged
			}
			if !opts.DryRun {
				if err := writeFile(dest+".unslop-new", want, mode); err != nil {
					return "", err
				}
			}
		}
	}
	return miseToml, nil
}

// fileMode returns the mode to write a template file with. Embedded files
// carry no permissions, so scripts are marked executable here.
func fileMode(rel string) fs.FileMode {
	if strings.HasSuffix(rel, ".sh") {
		return 0o755
	}
	return 0o644
}

// unslopVersionPlaceholder marks where mise.toml pins unslop. Copied by hand,
// it fails `mise install` loudly instead of installing some other version.
const unslopVersionPlaceholder = `"UNSLOP_VERSION"`

var releaseVersion = regexp.MustCompile(`^v?[0-9]+\.[0-9]+\.[0-9]+$`)

// pinUnslop pins unslop in mise.toml to the version doing the install, so
// browser.sh runs the same unslop that wrote it. A development build has no
// release to pin, so its line is left out and pinned is false.
func pinUnslop(miseToml []byte, version string) (out []byte, pinned bool) {
	if releaseVersion.MatchString(version) {
		return bytes.ReplaceAll(miseToml, []byte(unslopVersionPlaceholder), []byte(`"`+strings.TrimPrefix(version, "v")+`"`)), true
	}
	for _, line := range bytes.SplitAfter(miseToml, []byte("\n")) {
		if !bytes.Contains(line, []byte(unslopVersionPlaceholder)) {
			out = append(out, line...)
		}
	}
	return out, false
}

func writeFile(path string, data []byte, mode fs.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(path, data, mode); err != nil {
		return err
	}
	return os.Chmod(path, mode) // WriteFile keeps an existing file's mode
}

// runTools runs `mise install` in the target, but only when this run created
// mise.toml. An existing mise.toml belongs to the repo owner, who may want to
// review it before tools are installed from it.
func runTools(opts Options, target string, miseToml action) {
	fmt.Fprintln(opts.Out)
	switch miseToml {
	case same:
		opts.line("tools", opts.Styles.Step, "mise.toml unchanged; run 'just setup' to install or update tools")
		return
	case merged:
		opts.line("tools", opts.Styles.Warn, "skipped: your mise.toml differs (merge mise.toml.unslop-new, then run 'just setup')")
		return
	}
	if opts.DryRun {
		opts.line("tools", opts.Styles.Step, "would run: mise install")
		return
	}
	mise := commandFromEnv("UNSLOP_MISE", "mise")
	if mise == "" {
		opts.line("tools", opts.Styles.Warn, "skipped: mise isn't installed (https://mise.jdx.dev), then run 'just setup'")
		return
	}
	opts.line("tools", opts.Styles.Step, "running: mise install")
	if out, err := runIn(target, mise, "install"); err != nil {
		opts.line("tools", opts.Styles.Warn, "mise install failed; run 'just setup' to retry:\n"+indent(out))
	}
}

// setupSpecKit runs `specify init` if the target has no .specify/ yet, then
// installs the unslop constitution.
func setupSpecKit(opts Options, target string, res *Result, state *manifest) error {
	fmt.Fprintln(opts.Out)
	switch {
	case isDir(filepath.Join(target, ".specify")):
		opts.line("speckit", opts.Styles.Step, "already set up (.specify/ exists), skipping init")
	case opts.DryRun:
		opts.line("speckit", opts.Styles.Step, "would run: specify init --here --integration claude")
	default:
		specify := resolveSpecify(target)
		if specify == nil {
			res.SpecKitSkipped = true
			opts.line("speckit", opts.Styles.Warn, "SKIPPED: Spec Kit isn't installed yet.")
			fmt.Fprintln(opts.Out, "           Run 'just setup' in the target (mise installs it), then set it up as the next steps say.")
			return nil
		}
		opts.line("speckit", opts.Styles.Step, "running: specify init --here --integration claude")
		args := append([]string{}, specify[1:]...)
		args = append(args, "init", "--here", "--force", "--non-interactive",
			"--integration", "claude", "--ignore-agent-tools")
		if out, err := runIn(target, specify[0], args...); err != nil {
			return fmt.Errorf("specify init failed:\n%s", out)
		}
	}
	if opts.DryRun {
		return nil
	}
	return installConstitution(opts, target, state)
}

// resolveSpecify finds a way to run Spec Kit: UNSLOP_SPECIFY (used by tests),
// `specify` on PATH, mise's copy for this directory, then uv's uvx.
func resolveSpecify(target string) []string {
	if v, ok := os.LookupEnv("UNSLOP_SPECIFY"); ok {
		if isExecutable(v) {
			return []string{v}
		}
		return nil
	}
	if p, err := exec.LookPath("specify"); err == nil {
		return []string{p}
	}
	if mise := commandFromEnv("UNSLOP_MISE", "mise"); mise != "" {
		if _, err := runIn(target, mise, "which", "specify"); err == nil {
			return []string{mise, "exec", "--", "specify"}
		}
	}
	if p, err := exec.LookPath("uvx"); err == nil {
		return []string{p, "--from", "specify-cli", "specify"}
	}
	return nil
}

// installConstitution replaces Spec Kit's blank constitution with the unslop
// one. A customized constitution is left alone; the new version goes to
// constitution.md.unslop-new. The constitution is recorded in state unless
// it was left alone.
func installConstitution(opts Options, target string, state *manifest) error {
	path := filepath.Join(target, filepath.FromSlash(constitutionPath))
	have, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	rendered := strings.ReplaceAll(opts.Constitution, "TODO(RATIFICATION_DATE)", opts.Now().Format("2006-01-02"))

	switch {
	case bytes.Contains(have, []byte("[PROJECT_NAME]")):
		opts.line("speckit", opts.Styles.Step, "constitution set to the unslop principles")
		state.Files[constitutionPath] = normalizedHash([]byte(rendered))
		return os.WriteFile(path, []byte(rendered), 0o644)
	case withoutDateLine(string(have)) == withoutDateLine(opts.Constitution):
		opts.line("speckit", opts.Styles.Step, "constitution already up to date")
		state.Files[constitutionPath] = normalizedHash(have)
		return nil
	default:
		opts.line("speckit", opts.Styles.Warn, "constitution exists and differs -> constitution.md.unslop-new")
		return os.WriteFile(path+".unslop-new", []byte(rendered), 0o644)
	}
}

// withoutDateLine drops the Version/Ratified line, which holds install dates,
// so a constitution installed on another day still compares equal.
func withoutDateLine(s string) string {
	var keep []string
	for _, line := range strings.Split(strings.TrimRight(s, "\n"), "\n") {
		if !strings.HasPrefix(line, "**Version**") {
			keep = append(keep, line)
		}
	}
	return strings.Join(keep, "\n")
}

// manifest is .unslop.json. Files, Settings and Mise record what unslop
// wrote, so `unslop update` can tell the project's edits from an older
// release (see docs/update.md). A manifest without files is a legacy install.
type manifest struct {
	Version  string              `json:"version"`
	SpecKit  bool                `json:"speckit"`
	Lite     bool                `json:"lite"`
	Stack    string              `json:"stack"`
	Files    map[string]string   `json:"files"`              // path -> normalizedHash
	Settings map[string][]string `json:"settings,omitempty"` // settings.json entries by their place
	Mise     map[string]string   `json:"mise,omitempty"`     // mise.toml [tools] keys and values
}

func writeManifest(opts Options, target string, state manifest) error {
	state.Version, state.SpecKit, state.Lite, state.Stack = opts.Version, opts.SpecKit, opts.Lite, opts.StackName
	return saveManifest(target, state)
}

func saveManifest(target string, state manifest) error {
	data, err := encodeManifest(state)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(target, ManifestFile), data, 0o644)
}

func encodeManifest(state manifest) ([]byte, error) {
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

func printSummary(opts Options, res Result) {
	fmt.Fprintf(opts.Out, "\n%s %d to add, %d already identical, %d to merge by hand\n",
		opts.Styles.Heading.render("unslop:"), res.Added, res.Same, res.Merge)
	if res.Merge > 0 {
		if opts.DryRun {
			fmt.Fprintln(opts.Out, "  Existing files are kept; new versions are saved as <file>.unslop-new.")
		} else {
			fmt.Fprintln(opts.Out, "  Merge each <file>.unslop-new into <file>, then delete the .unslop-new files.")
		}
	}
	if opts.DryRun {
		return
	}
	steps := []string{"Fill in 'What this repo is' in AGENTS.md."}
	if opts.Stack == nil {
		steps = append(steps, "Implement the five recipes: define each one in the Justfile, replacing the placeholder from .unslop/recipes.just (see stacks/ in the unslop repo).")
	} else {
		steps = append(steps, "Follow the first-run notes for "+opts.StackName+": "+stackFirstRunURL(opts.StackName))
	}
	if opts.Lite || opts.Stack != nil {
		steps = append(steps, "Run: just setup && just check")
	} else {
		steps = append(steps, "Add your stack's tools to mise.toml, then run: just setup && just check")
	}
	if res.SpecKitSkipped {
		steps = append(steps, "After 'just setup', set up Spec Kit: specify init --here --integration claude. Commit, then run 'unslop update' to install the unslop constitution.")
	}
	steps = append(steps, "Open Claude Code here and trust the folder. Until you do, it ignores the allow rules in .claude/settings.json, so it asks permission for everything (every fresh clone too).")
	fmt.Fprintln(opts.Out, "\n"+opts.Styles.Heading.render("Next steps:"))
	for i, step := range steps {
		fmt.Fprintf(opts.Out, "  %d. %s\n", i+1, step)
	}
}

// stackFirstRunURL links to the "First run on a fresh scaffold" section of a
// stack's notes, stacks/<name>.md in the unslop repo.
func stackFirstRunURL(stackName string) string {
	return "https://github.com/echjosc/unslop/blob/main/stacks/" + stackName + ".md#first-run-on-a-fresh-scaffold"
}

// commandFromEnv returns the command to run for a tool: the path in the env
// var if set (and executable), otherwise the name if it's on PATH.
func commandFromEnv(envVar, name string) string {
	if v, ok := os.LookupEnv(envVar); ok {
		if isExecutable(v) {
			return v
		}
		return ""
	}
	if p, err := exec.LookPath(name); err == nil {
		return p
	}
	return ""
}

func runIn(dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isExecutable(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir() && info.Mode()&0o111 != 0
}

func indent(s string) string {
	lines := strings.Split(strings.TrimRight(s, "\n"), "\n")
	for i, l := range lines {
		lines[i] = "    " + l
	}
	return strings.Join(lines, "\n")
}
