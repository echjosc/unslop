package unslop

import (
	"io/fs"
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
