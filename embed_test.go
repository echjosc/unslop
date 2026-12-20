package unslop

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// go:embed skips dotfiles unless the pattern uses "all:". This guards against
// someone simplifying the directive and silently shipping a harness without
// .claude/ or .github/.
func TestTemplateIncludesDotfiles(t *testing.T) {
	for _, path := range []string{
		".claude/settings.json",
		".claude/hooks/check-on-stop.sh",
		".claude/agents/unslop-reviewer.md",
		".claude/skills/unslop-verify/SKILL.md",
		".github/workflows/check.yml",
		"AGENTS.md",
		"Justfile",
	} {
		if _, err := fs.Stat(Template(), path); err != nil {
			t.Errorf("embedded template is missing %s: %v", path, err)
		}
	}
}

// An allow-listed script must never run a command passed to it as arguments:
// the allow rule matches by prefix, so it would auto-approve anything after it.
// scratch.sh once had a run subcommand that did exactly that, and it was removed.
// Review any change here with that in mind before updating the list.
var expectedAllowRules = []string{
	"Bash(just:*)",
	"Bash(.claude/skills/unslop-verify/bin/devserver.sh:*)",
	"Bash(.claude/skills/unslop-verify/bin/scratch.sh:*)",
	"Bash(.claude/skills/unslop-verify/bin/browser.sh:*)",
	"Bash(git status:*)",
	"Bash(git diff:*)",
	"Bash(git log:*)",
	"Bash(git show:*)",
}

func TestSettingsAllowRulesAreExactlyTheReviewedList(t *testing.T) {
	b, err := fs.ReadFile(Template(), ".claude/settings.json")
	if err != nil {
		t.Fatal(err)
	}
	var settings struct {
		Permissions struct {
			Allow []string `json:"allow"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(b, &settings); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(settings.Permissions.Allow, expectedAllowRules) {
		t.Errorf("settings.json allow rules changed:\n got  %q\n want %q\nCheck that no allow-listed script runs its arguments, then update expectedAllowRules.", settings.Permissions.Allow, expectedAllowRules)
	}
}

// A stack's settings.json replaces the template's, so it must be the
// template's with only these allow rules added, each reviewed like the list
// above: serverfn.sh passes its arguments to node as data and never runs them.
var expectedStackAllowRules = map[string][]string{
	"tanstack-start-cloudflare": {"Bash(.claude/skills/unslop-verify/bin/serverfn.sh:*)"},
}

func TestStackSettingsAreTheTemplatesPlusReviewedAllowRules(t *testing.T) {
	parse := func(fsys fs.FS) map[string]any {
		t.Helper()
		b, err := fs.ReadFile(fsys, ".claude/settings.json")
		if err != nil {
			t.Fatal(err)
		}
		var settings map[string]any
		if err := json.Unmarshal(b, &settings); err != nil {
			t.Fatal(err)
		}
		return settings
	}
	template := parse(Template())
	for _, name := range StackNames() {
		stack, err := Stack(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := fs.Stat(stack, ".claude/settings.json"); err != nil {
			if len(expectedStackAllowRules[name]) > 0 {
				t.Errorf("stack %s has no .claude/settings.json for its allow rules %q", name, expectedStackAllowRules[name])
			}
			continue
		}
		settings := parse(stack)
		permissions := settings["permissions"].(map[string]any)
		var extra []string
		var rest []any
		for _, rule := range permissions["allow"].([]any) {
			if slices.Contains(expectedStackAllowRules[name], rule.(string)) {
				extra = append(extra, rule.(string))
			} else {
				rest = append(rest, rule)
			}
		}
		if !slices.Equal(extra, expectedStackAllowRules[name]) {
			t.Errorf("stack %s allow rules: got extra %q, want %q", name, extra, expectedStackAllowRules[name])
		}
		permissions["allow"] = rest
		if !reflect.DeepEqual(settings, template) {
			t.Errorf("stacks/%s/.claude/settings.json differs from the template's by more than its reviewed allow rules %q: keep it in step with template/.claude/settings.json", name, expectedStackAllowRules[name])
		}
	}
}

func TestConstitutionHasDatePlaceholder(t *testing.T) {
	if !strings.Contains(Constitution, "TODO(RATIFICATION_DATE)") {
		t.Error("constitution must contain TODO(RATIFICATION_DATE) for the install date")
	}
	if !strings.Contains(Constitution, "follows the unslop method") {
		t.Error("constitution must identify itself as the unslop constitution")
	}
}

func TestStackNames(t *testing.T) {
	if got := strings.Join(StackNames(), ","); got != "tanstack-start-cloudflare" {
		t.Errorf("StackNames() = %q", got)
	}
}

func TestUnknownStackListsValidNames(t *testing.T) {
	_, err := Stack("nope")
	if err == nil || !strings.Contains(err.Error(), "tanstack-start-cloudflare") {
		t.Errorf("Stack(nope) error = %v, want it to list valid names", err)
	}
}

// unslop init links each stack's next steps to this heading's anchor
// (#first-run-on-a-fresh-scaffold), so renaming it breaks the link.
func TestEveryStackHasFirstRunNotes(t *testing.T) {
	for _, name := range StackNames() {
		notes, err := fs.ReadFile(stacksFS, "stacks/"+name+".md")
		if err != nil {
			t.Errorf("stack %s has no notes: %v", name, err)
			continue
		}
		if !strings.Contains(string(notes), "\n## First run on a fresh scaffold\n") {
			t.Errorf("stacks/%s.md needs a '## First run on a fresh scaffold' section", name)
		}
	}
}

// The legacy table is frozen: every row must name a file whose content still
// hashes to the blob it was generated from, for each of the five releases.
func TestLegacyTableIsComplete(t *testing.T) {
	index, err := fs.ReadFile(Legacy(), "index.tsv")
	if err != nil {
		t.Fatal(err)
	}
	releases := map[string]bool{}
	for _, line := range strings.Split(strings.TrimSuffix(string(index), "\n"), "\n") {
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			t.Fatalf("index.tsv line %q: want 4 tab-separated fields", line)
		}
		releases[fields[0]] = true
		data, err := fs.ReadFile(Legacy(), "files/"+fields[3])
		if err != nil {
			t.Errorf("%s: %v", line, err)
			continue
		}
		sum := sha1.Sum(append([]byte(fmt.Sprintf("blob %d\x00", len(data))), data...))
		if hex.EncodeToString(sum[:]) != fields[3] {
			t.Errorf("files/%s doesn't hash to its name", fields[3])
		}
	}
	for _, release := range []string{"v0.1.0", "v0.1.1", "v0.1.2", "v0.2.0", "v0.3.0"} {
		if !releases[release] {
			t.Errorf("index.tsv has no rows for %s", release)
		}
	}
}

// Agents suggested the owner: commit prefix for their own work five times in
// tripmates; the reviewer skips owner: commits, so that hides agent work.
func TestAgentsForbidsSuggestingTheOwnerPrefix(t *testing.T) {
	agents, err := fs.ReadFile(Template(), "AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(agents), "**Never suggest the `owner:` commit prefix for your work.**") {
		t.Error("template AGENTS.md must forbid suggesting the owner: prefix")
	}
}

// Reports lived only in chat, so the reviewer couldn't check earlier evidence.
func TestReportsAreSavedAndReviewed(t *testing.T) {
	for path, wants := range map[string][]string{
		"AGENTS.md":                         {"specs/<feature>/reports/<phase-or-task>.md", "docs/reports/<YYYY-MM-DD>-<short-task-name>.md"},
		".claude/agents/unslop-reviewer.md": {"specs/*/reports/*.md", "docs/reports/*.md", "browser.sh show <run-id>", "A task in the range without a report file is a finding"},
	} {
		b, err := fs.ReadFile(Template(), path)
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range wants {
			if !strings.Contains(string(b), want) {
				t.Errorf("template %s should say %q", path, want)
			}
		}
	}
}
