package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/echjosc/unslop/internal/browse"
)

func runCLI(t *testing.T, args ...string) (err error, stdout, stderr string) {
	t.Helper()
	var out, errOut bytes.Buffer
	err = execute(context.Background(), args, &out, &errOut)
	return err, out.String(), errOut.String()
}

func TestVersionCommand(t *testing.T) {
	err, out, _ := runCLI(t, "version")
	if err != nil || !strings.HasPrefix(out, "unslop ") {
		t.Errorf("version: err %v, output %q", err, out)
	}
}

func TestVersionFlag(t *testing.T) {
	err, out, _ := runCLI(t, "--version")
	if err != nil || !strings.Contains(out, currentVersion()) {
		t.Errorf("--version: err %v, output %q", err, out)
	}
}

func TestNoArgsShowsHelp(t *testing.T) {
	err, out, _ := runCLI(t)
	if err != nil || !strings.Contains(out, "init") {
		t.Errorf("no args should list commands: err %v, output %q", err, out)
	}
}

func TestUnknownCommandFails(t *testing.T) {
	if err, _, _ := runCLI(t, "nope"); err == nil {
		t.Error("unknown command should fail")
	}
}

func TestInitRejectsUnknownFlag(t *testing.T) {
	err, _, errOut := runCLI(t, "init", "--nope")
	if err == nil || !strings.Contains(err.Error()+errOut, "unknown flag") {
		t.Errorf("unknown flag: err %v, stderr %q", err, errOut)
	}
}

func TestInitRejectsTwoDirectories(t *testing.T) {
	if err, _, _ := runCLI(t, "init", "a", "b"); err == nil {
		t.Error("init with two directories should fail")
	}
}

func TestInitFlagsWorkInAnyOrder(t *testing.T) {
	t.Setenv("UNSLOP_MISE", "")
	t.Setenv("UNSLOP_SPECIFY", "")
	dir := t.TempDir()
	err, out, errOut := runCLI(t, "init", "--dry-run", dir, "--no-speckit")
	if err != nil {
		t.Fatalf("err %v, stderr %s", err, errOut)
	}
	if !strings.Contains(out, "dry run") {
		t.Error("expected a dry run")
	}
	if strings.Contains(out, "speckit") {
		t.Error("--no-speckit after the directory should still apply")
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("dry run wrote files")
	}
}

func TestInitWritesByDefault(t *testing.T) {
	t.Setenv("UNSLOP_MISE", "")
	t.Setenv("UNSLOP_SPECIFY", "")
	dir := t.TempDir()
	if err, _, errOut := runCLI(t, "init", dir, "--no-speckit", "--no-tools"); err != nil {
		t.Fatalf("err %v, stderr %s", err, errOut)
	}
	if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err != nil {
		t.Error("init should write files by default")
	}
}

func TestInitMissingDirectory(t *testing.T) {
	err, _, _ := runCLI(t, "init", filepath.Join(t.TempDir(), "nope"), "--no-speckit")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing directory: err %v", err)
	}
}

// Piped or redirected output must stay plain text, with no color codes.
func TestInitOutputHasNoColorWhenNotATerminal(t *testing.T) {
	t.Setenv("UNSLOP_MISE", "")
	t.Setenv("UNSLOP_SPECIFY", "")
	err, out, _ := runCLI(t, "init", t.TempDir(), "--dry-run", "--no-speckit")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "\x1b[") {
		t.Errorf("output contains ANSI escape codes:\n%q", out)
	}
}

func TestInitUnknownStackListsValidNames(t *testing.T) {
	dir := t.TempDir()
	err, _, errOut := runCLI(t, "init", dir, "--stack", "nope")
	if err == nil || !strings.Contains(err.Error()+errOut, "tanstack-start-cloudflare") {
		t.Errorf("unknown stack: err %v, stderr %q", err, errOut)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("an unknown stack must fail before writing anything")
	}
}

func TestInitLiteStackDryRun(t *testing.T) {
	t.Setenv("UNSLOP_MISE", "")
	t.Setenv("UNSLOP_SPECIFY", "")
	dir := t.TempDir()
	err, out, errOut := runCLI(t, "init", dir, "--lite", "--stack", "tanstack-start-cloudflare", "--dry-run")
	if err != nil {
		t.Fatalf("err %v, stderr %s", err, errOut)
	}
	if !strings.Contains(out, "unslop: 11 to add") || strings.Contains(out, "speckit") {
		t.Errorf("want 11 files (with serverfn.sh and serverfn.mjs) and no Spec Kit, got:\n%s", out)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Error("dry run wrote files")
	}
}

func TestInitRecordsStackInManifest(t *testing.T) {
	t.Setenv("UNSLOP_MISE", "")
	t.Setenv("UNSLOP_SPECIFY", "")
	dir := t.TempDir()
	if err, _, errOut := runCLI(t, "init", dir, "--stack", "tanstack-start-cloudflare", "--no-speckit", "--no-tools"); err != nil {
		t.Fatalf("err %v, stderr %s", err, errOut)
	}
	manifest, err := os.ReadFile(filepath.Join(dir, ".unslop.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifest), `"stack": "tanstack-start-cloudflare"`) {
		t.Errorf(".unslop.json should record the stack, got:\n%s", manifest)
	}
}

func TestUpdateDryRunAfterInit(t *testing.T) {
	t.Setenv("UNSLOP_MISE", "")
	t.Setenv("UNSLOP_SPECIFY", "")
	dir := t.TempDir()
	if err, _, _ := runCLI(t, "update", dir, "--dry-run"); err == nil || !strings.Contains(err.Error(), "unslop init") {
		t.Errorf("update before init: err %v, want a pointer to unslop init", err)
	}
	if err, _, errOut := runCLI(t, "init", dir, "--stack", "tanstack-start-cloudflare", "--no-speckit", "--no-tools"); err != nil {
		t.Fatalf("init: err %v, stderr %s", err, errOut)
	}
	err, out, errOut := runCLI(t, "update", "--dry-run", dir)
	if err != nil {
		t.Fatalf("update: err %v, stderr %s", err, errOut)
	}
	if !strings.Contains(out, "stack tanstack-start-cloudflare") || !strings.Contains(out, "0 to replace, add or remove") {
		t.Errorf("want the recorded stack and nothing to change, got:\n%s", out)
	}
}

func TestBrowseRunExitCodes(t *testing.T) {
	scenario := filepath.Join(t.TempDir(), "scenario.json")
	if err := os.WriteFile(scenario, []byte(`{"viewports": ["phone"], "steps": [{"goto": "/"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name string
		args []string
		code int
	}{
		{"unknown flag", []string{"browse", "run", "--nope", scenario}, browse.ExitUsage},
		{"no scenario", []string{"browse", "run", "--url", "http://localhost:5173"}, browse.ExitUsage},
		{"no url", []string{"browse", "run", scenario}, browse.ExitUsage},
		{"remote url", []string{"browse", "run", "--url", "https://example.com", scenario}, browse.ExitUsage},
		{"no chrome", []string{"browse", "run", "--url", "http://localhost:5173", scenario}, browse.ExitMissing},
		{"show without id", []string{"browse", "show"}, browse.ExitUsage},
		{"show bad id", []string{"browse", "show", "../x"}, browse.ExitUsage},
		{"rerun unknown flag", []string{"browse", "rerun", "--nope", "20261219-213356-a1b2c3"}, browse.ExitUsage},
		{"rerun bad id", []string{"browse", "rerun", "--url", "http://localhost:5173", "x"}, browse.ExitUsage},
	}
	t.Setenv("UNSLOP_CHROME", filepath.Join(t.TempDir(), "no-chrome"))
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err, _, _ := runCLI(t, c.args...)
			var exit *browse.ExitError
			if !errors.As(err, &exit) || exit.Code != c.code {
				t.Errorf("err = %v, want exit code %d", err, c.code)
			}
		})
	}
}
