package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// These tests run the installed scratch.sh in a scratch repo.

type scratchRepo struct {
	t      *testing.T
	dir    string
	script string
}

func newScratchRepo(t *testing.T) *scratchRepo {
	t.Helper()
	requireTools(t, "bash", "git")
	dir := installInto(t)
	gitIn(t, dir, "init", "-q")
	return &scratchRepo{t: t, dir: dir, script: filepath.Join(dir, ".claude/skills/unslop-verify/bin/scratch.sh")}
}

func (r *scratchRepo) run(args ...string) (string, error) {
	r.t.Helper()
	cmd := exec.Command(r.script, args...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func (r *scratchRepo) mustRun(args ...string) string {
	r.t.Helper()
	out, err := r.run(args...)
	if err != nil {
		r.t.Fatalf("scratch.sh %v: %v\n%s", args, err, out)
	}
	return out
}

// untracked lists what the Stop hook counts as untracked in dir.
func untracked(t *testing.T, dir string) string {
	t.Helper()
	cmd := exec.Command("git", "ls-files", "--others", "--exclude-standard")
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func sameFile(t *testing.T, a, b string) bool {
	t.Helper()
	ia, errA := os.Stat(a)
	ib, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(ia, ib)
}

func TestScratchNewAndClean(t *testing.T) {
	r := newScratchRepo(t)
	path := strings.TrimSpace(r.mustRun("new", "api-check_2"))
	if want := filepath.Join(r.dir, ".tmp/scratch/api-check_2"); !sameFile(t, path, want) {
		t.Fatalf("new printed %q, want %s", path, want)
	}
	if out, err := r.run("new", "api-check_2"); err == nil || !strings.Contains(out, "already exists") {
		t.Errorf("new on an existing folder should fail and say so, got %v: %s", err, out)
	}
	r.mustRun("clean", "api-check_2")
	if exists(path) {
		t.Error("clean should delete the folder")
	}
	if out := r.mustRun("clean", "api-check_2"); !strings.Contains(out, "nothing to delete") {
		t.Errorf("cleaning a missing folder should succeed and say so, got: %s", out)
	}
}

// Untracked files would trip the Stop hook, and init never edits an existing
// .gitignore, so scratch.sh keeps its folder out of git with info/exclude.
func TestScratchStaysOutOfGitWithoutTouchingGitignore(t *testing.T) {
	r := newScratchRepo(t)
	exclude := filepath.Join(r.dir, ".git/info/exclude")
	if err := os.WriteFile(exclude, []byte("my-own-pattern\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before := untracked(t, r.dir)
	path := strings.TrimSpace(r.mustRun("new", "a"))
	if err := os.WriteFile(filepath.Join(path, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.mustRun("new", "b")
	if after := untracked(t, r.dir); after != before {
		t.Errorf("scratch files should not show as untracked:\nbefore:\n%s\nafter:\n%s", before, after)
	}
	if got := read(t, exclude); got != "my-own-pattern\n/.tmp/scratch/\n" {
		t.Errorf("info/exclude should keep its lines and gain /.tmp/scratch/ once, got:\n%s", got)
	}
	if exists(filepath.Join(r.dir, ".gitignore")) {
		t.Error("scratch.sh must not create a .gitignore")
	}
}

func TestScratchRejectsNamesThatAreNotPlain(t *testing.T) {
	r := newScratchRepo(t)
	cases := map[string]string{
		"":       "a name is required",
		"a/b":    "contains '/'",
		"../x":   "contains '/'",
		"/tmp":   "contains '/'",
		"..":     "contains '..'",
		"a..b":   "contains '..'",
		"-rf":    "starts with '-'",
		"--help": "starts with '-'",
		"a.b":    "other than letters",
		"a b":    "other than letters",
		"a*":     "other than letters",
		"ü":      "other than letters",
		"x\ny":   "other than letters",
	}
	for name, why := range cases {
		for _, command := range []string{"new", "clean"} {
			out, err := r.run(command, name)
			if err == nil {
				t.Errorf("%s %q should fail, got: %s", command, name, out)
			}
			if !strings.Contains(out, why) {
				t.Errorf("%s %q should say %q, got: %s", command, name, why, out)
			}
		}
	}
	if exists(filepath.Join(r.dir, ".tmp")) {
		t.Error("rejected names must not create anything")
	}
}

// clean deletes only inside .tmp/scratch/: a name can't climb out, and a
// symlink in there loses the link, not what it points at.
func TestScratchCleanStaysInsideTheScratchFolder(t *testing.T) {
	r := newScratchRepo(t)
	keep := filepath.Join(r.dir, "keep")
	if err := os.WriteFile(keep, []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	sibling := filepath.Join(r.dir, ".tmp/other")
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	r.mustRun("new", "a")
	link := filepath.Join(r.dir, ".tmp/scratch/link")
	if err := os.Symlink(r.dir, link); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"..", "../..", "../other", r.dir} {
		if out, err := r.run("clean", name); err == nil {
			t.Errorf("clean %q should be rejected, got: %s", name, out)
		}
	}
	r.mustRun("clean", "link")
	if exists(link) {
		t.Error("clean link should remove the symlink")
	}
	for _, path := range []string{keep, sibling, filepath.Join(r.dir, ".git/HEAD"), filepath.Join(r.dir, ".tmp/scratch/a")} {
		if !exists(path) {
			t.Errorf("%s should still exist", path)
		}
	}
}

func TestScratchCleanAll(t *testing.T) {
	r := newScratchRepo(t)
	sibling := filepath.Join(r.dir, ".tmp/other")
	if err := os.MkdirAll(sibling, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a", "b", "c"} {
		r.mustRun("new", name)
	}
	r.mustRun("clean", "--all")
	if exists(filepath.Join(r.dir, ".tmp/scratch")) {
		t.Error("clean --all should delete every scratch folder")
	}
	if !exists(sibling) {
		t.Error("clean --all must leave the rest of .tmp/ alone")
	}
	r.mustRun("clean", "--all") // nothing left is fine
	if out := strings.TrimSpace(r.mustRun("new", "a")); !exists(out) {
		t.Errorf("new after clean --all should work, printed %q", out)
	}
}

func TestScratchWorksInAWorktree(t *testing.T) {
	main := newScratchRepo(t)
	gitIn(t, main.dir, "add", "-A")
	gitIn(t, main.dir, "commit", "-qm", "harness")
	worktree := filepath.Join(t.TempDir(), "wt")
	gitIn(t, main.dir, "worktree", "add", "-q", worktree)
	wt := &scratchRepo{t: t, dir: worktree, script: filepath.Join(worktree, ".claude/skills/unslop-verify/bin/scratch.sh")}

	main.mustRun("new", "x")
	path := strings.TrimSpace(wt.mustRun("new", "x"))
	if want := filepath.Join(worktree, ".tmp/scratch/x"); !sameFile(t, path, want) {
		t.Fatalf("the worktree's scratch should be in the worktree, %s; new printed %q", want, path)
	}
	if err := os.WriteFile(filepath.Join(path, "f"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := untracked(t, worktree); out != "" {
		t.Errorf("the worktree should have nothing untracked, got:\n%s", out)
	}
	wt.mustRun("clean", "--all")
	if exists(path) {
		t.Error("clean --all in the worktree should delete its scratch")
	}
	if !exists(filepath.Join(main.dir, ".tmp/scratch/x")) {
		t.Error("clean --all in the worktree must not touch the main checkout's scratch")
	}
}

func TestScratchFailsOutsideAGitRepo(t *testing.T) {
	r := newScratchRepo(t)
	outside := t.TempDir()
	for _, args := range [][]string{{"new", "a"}, {"clean", "a"}, {"clean", "--all"}} {
		cmd := exec.Command(r.script, args...)
		cmd.Dir = outside
		cmd.Env = append(os.Environ(), "GIT_CEILING_DIRECTORIES="+filepath.Dir(outside))
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Errorf("%v outside a git repo should fail, got: %s", args, out)
		}
		if !strings.Contains(string(out), "is not inside a git repository") {
			t.Errorf("%v should say it needs a git repo, got: %s", args, out)
		}
	}
	if exists(filepath.Join(outside, ".tmp")) {
		t.Error("nothing should be created outside a git repo")
	}
}
