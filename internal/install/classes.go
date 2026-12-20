package install

// ownership says who a harness file belongs to, which decides what
// `unslop update` may do with it (see docs/update.md, "Classification").
type ownership string

const (
	// owned files are unslop's: update replaces them, and a local edit is drift.
	owned ownership = "owned"
	// seeded files are the project's once edited: update replaces them only
	// while they still match what unslop wrote.
	seeded ownership = "seeded"
	// shared files hold both unslop's and the project's content, kept apart
	// by markers, imports or entries.
	shared ownership = "shared"
)

// constitutionPath is where Spec Kit keeps the constitution unslop installs.
const constitutionPath = ".specify/memory/constitution.md"

// classes gives every file init installs exactly one ownership class. A test
// fails if a template or stack file is missing here.
var classes = map[string]ownership{
	".claude/hooks/check-on-stop.sh":                owned,
	".claude/agents/unslop-reviewer.md":             owned,
	".claude/skills/unslop-verify/SKILL.md":         owned,
	".claude/skills/unslop-verify/bin/README.md":    owned,
	".claude/skills/unslop-verify/bin/devserver.sh": owned,
	".claude/skills/unslop-verify/bin/scratch.sh":   owned,
	".claude/skills/unslop-verify/bin/browser.sh":   owned,
	".claude/skills/unslop-verify/bin/serverfn.sh":  owned,
	".claude/skills/unslop-verify/bin/serverfn.mjs": owned,
	".claude/skills/unslop-ladder/SKILL.md":         owned,
	".claude/skills/unslop-garden/SKILL.md":         owned,
	".unslop/recipes.just":                          owned,
	constitutionPath:                                owned,

	"ROADMAP.md":                  seeded,
	"docs/FEATURE-MAP.md":         seeded,
	"contracts/README.md":         seeded,
	"CLAUDE.md":                   seeded,
	".github/workflows/check.yml": seeded,
	"vitest.config.ts":            seeded,
	"Justfile":                    seeded,

	"AGENTS.md":             shared,
	".claude/settings.json": shared,
	"mise.toml":             shared,
}
