package install

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/echjosc/unslop"
)

func readManifest(t *testing.T, dir string) manifest {
	t.Helper()
	var m manifest
	if err := json.Unmarshal([]byte(read(t, filepath.Join(dir, ManifestFile))), &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestNormalizedHashIgnoresLineEndingsAndFinalNewlines(t *testing.T) {
	want := normalizedHash([]byte("a\nb\n"))
	for _, content := range []string{"a\nb", "a\nb\n\n\n", "a\r\nb\r\n"} {
		if got := normalizedHash([]byte(content)); got != want {
			t.Errorf("normalizedHash(%q) = %s, want %s", content, got, want)
		}
	}
	if normalizedHash([]byte("a\nc\n")) == want {
		t.Error("different content must hash differently")
	}
	if !strings.HasPrefix(want, "sha256:") {
		t.Errorf("hash %s should start with sha256:", want)
	}
}

func TestManifestRecordsOwnedAndSeededFiles(t *testing.T) {
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	opts.SpecKit = true
	t.Setenv("UNSLOP_SPECIFY", fakeSpecify(t))
	mustRun(t, opts)
	m := readManifest(t, dir)

	for _, rel := range []string{
		".claude/hooks/check-on-stop.sh",
		".claude/skills/unslop-verify/bin/browser.sh",
		".unslop/recipes.just",
		"CLAUDE.md",
		"Justfile",
		".github/workflows/check.yml",
		"vitest.config.ts",
		constitutionPath,
	} {
		want := normalizedHash([]byte(read(t, filepath.Join(dir, filepath.FromSlash(rel)))))
		if m.Files[rel] != want {
			t.Errorf("files[%s] = %q, want the hash of the installed file %s", rel, m.Files[rel], want)
		}
	}
	for _, rel := range []string{"AGENTS.md", ".claude/settings.json", "mise.toml"} {
		if _, ok := m.Files[rel]; ok {
			t.Errorf("shared file %s must not be recorded by hash", rel)
		}
	}
}

func TestManifestRecordsTheAgentsBlockOnly(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	m := readManifest(t, dir)

	agents := read(t, filepath.Join(dir, "AGENTS.md"))
	block, err := agentsBlock([]byte(agents))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(block), "What this repo is") || !strings.Contains(string(block), "## Hard rules") {
		t.Errorf("the block should hold unslop's rules and not the project's description, got:\n%s", block)
	}
	if m.Files[agentsBlockKey] != normalizedHash(block) {
		t.Errorf("files[%s] = %q, want the hash of the block %s", agentsBlockKey, m.Files[agentsBlockKey], normalizedHash(block))
	}
	described := strings.Replace(agents, "## What this repo is\n", "## What this repo is\n\nA project of our own.\n", 1)
	if got, err := agentsBlock([]byte(described)); err != nil || string(got) != string(block) {
		t.Errorf("editing outside the markers changed the block (err %v)", err)
	}
}

func TestAgentsBlockNeedsOneMarkerPair(t *testing.T) {
	start := "<!-- unslop:start (managed) -->\n"
	end := "<!-- unslop:end -->\n"
	for name, content := range map[string]string{
		"no markers":   "# AGENTS.md\n",
		"no end":       start + "rules\n",
		"no start":     "rules\n" + end,
		"out of order": end + "rules\n" + start,
		"two starts":   start + start + "rules\n" + end,
		"two ends":     start + "rules\n" + end + end,
	} {
		if _, err := agentsBlock([]byte(content)); err == nil {
			t.Errorf("%s: want an error", name)
		}
	}
	got, err := agentsBlock([]byte("mine\r\n" + start + "rules\r\n" + end + "mine too\n"))
	if err != nil || string(got) != "rules\n" {
		t.Errorf("agentsBlock = %q, %v; want the line between the markers", got, err)
	}
}

func TestManifestRecordsSettingsEntries(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	m := readManifest(t, dir)

	if !slices.Contains(m.Settings["permissions.allow"], "Bash(just:*)") {
		t.Errorf("permissions.allow = %v, want it to include Bash(just:*)", m.Settings["permissions.allow"])
	}
	if !slices.Contains(m.Settings["permissions.deny"], "Bash(git commit:*)") {
		t.Errorf("permissions.deny = %v, want it to include Bash(git commit:*)", m.Settings["permissions.deny"])
	}
	if want := []string{`"$CLAUDE_PROJECT_DIR"/.claude/hooks/check-on-stop.sh`}; !slices.Equal(m.Settings["hooks.Stop"], want) {
		t.Errorf("hooks.Stop = %v, want %v", m.Settings["hooks.Stop"], want)
	}
}

func TestManifestRecordsMiseToolsWithThePin(t *testing.T) {
	dir := t.TempDir()
	opts, _ := stackOpts(t, dir)
	opts.Version = "v1.2.3"
	mustRun(t, opts)
	m := readManifest(t, dir)

	want := map[string]string{
		"just":                  "latest",
		"jq":                    "latest",
		"uv":                    "latest",
		"pipx:specify-cli":      "latest",
		"github:echjosc/unslop": "1.2.3",
		"node":                  "lts",
		"pnpm":                  "latest",
	}
	if len(m.Mise) != len(want) {
		t.Errorf("mise = %v, want %v", m.Mise, want)
	}
	for key, value := range want {
		if m.Mise[key] != value {
			t.Errorf("mise[%s] = %q, want %q", key, m.Mise[key], value)
		}
	}
}

// A file that already existed and differed was not written by unslop, so
// nothing about it may be recorded as unslop's.
func TestManifestSkipsFilesUnslopDidNotWrite(t *testing.T) {
	dir := t.TempDir()
	writeRepoFile(t, dir, "CLAUDE.md", "my own notes\n")
	writeRepoFile(t, dir, ".claude/settings.json", "{}\n")
	writeRepoFile(t, dir, "mise.toml", "[tools]\ngo = \"1.25\"\n")
	opts, _ := testOpts(t, dir)
	mustRun(t, opts)
	m := readManifest(t, dir)

	if _, ok := m.Files["CLAUDE.md"]; ok {
		t.Error("a CLAUDE.md that differed must not be recorded")
	}
	if m.Settings != nil || m.Mise != nil {
		t.Errorf("settings = %v, mise = %v, want neither recorded", m.Settings, m.Mise)
	}
	if _, ok := m.Files[".claude/hooks/check-on-stop.sh"]; !ok {
		t.Error("the hook unslop added must still be recorded")
	}
}

func TestLiteManifestHasFilesButNoMise(t *testing.T) {
	dir := t.TempDir()
	opts, _ := testOpts(t, dir)
	opts.Lite = true
	mustRun(t, opts)
	raw := read(t, filepath.Join(dir, ManifestFile))
	if strings.Contains(raw, `"mise"`) {
		t.Errorf("a lite install has no mise.toml, so no mise key:\n%s", raw)
	}
	if m := readManifest(t, dir); m.Files["CLAUDE.md"] == "" || m.Settings == nil {
		t.Errorf("lite manifest = %+v, want CLAUDE.md and settings recorded", m)
	}
}

// Every mise.toml unslop ships must be readable by miseTools, or init can't
// record it.
func TestMiseToolsReadsEveryShippedMiseToml(t *testing.T) {
	sources := []fs.FS{unslop.Template()}
	for _, name := range unslop.StackNames() {
		stack, err := unslop.Stack(name)
		if err != nil {
			t.Fatal(err)
		}
		sources = append(sources, stack)
	}
	for _, fsys := range sources {
		content, err := fs.ReadFile(fsys, "mise.toml")
		if os.IsNotExist(err) {
			continue
		} else if err != nil {
			t.Fatal(err)
		}
		if _, err := miseTools(content); err != nil {
			t.Error(err)
		}
	}
}

func TestMiseToolsRejectsLinesItCannotRead(t *testing.T) {
	for _, content := range []string{
		"[tools]\nnode = { version = \"22\" }\n",
		"[tools]\njust = \"latest\"\njust = \"1.59.0\"\n",
		"[tools]\njust\n",
		"[tools]\njust = \"latest\" trailing\n",
	} {
		if _, err := miseTools([]byte(content)); err == nil {
			t.Errorf("miseTools(%q) should fail", content)
		}
	}
	tools, err := miseTools([]byte("[env]\nFOO = 1\n[tools]\n\"pipx:specify-cli\" = \"latest\"   # comment\n"))
	if err != nil || len(tools) != 1 || tools["pipx:specify-cli"] != "latest" {
		t.Errorf("miseTools = %v, %v; want only pipx:specify-cli = latest", tools, err)
	}
}
