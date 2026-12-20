package browse

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"
)

var runIDPattern = regexp.MustCompile(`^[0-9]{8}-[0-9]{6}-[0-9a-f]{6}$`)

// loadRecord reads run.json of a stored run and returns it with the run's folder.
func loadRecord(dir, id string) (Record, string, error) {
	if !runIDPattern.MatchString(id) {
		return Record{}, "", exitError(ExitUsage, "not a run id: %q. Ids look like 20261219-213356-a1b2c3, as browse run prints them", id)
	}
	root, err := EvidenceRoot(dir)
	if err != nil {
		return Record{}, "", err
	}
	runDir := filepath.Join(root, id)
	data, err := os.ReadFile(filepath.Join(runDir, "run.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return Record{}, "", exitError(ExitUsage, "no run %s in %s", id, root)
	}
	if err != nil {
		return Record{}, "", err
	}
	var rec Record
	if err := json.Unmarshal(data, &rec); err != nil {
		return Record{}, "", fmt.Errorf("%s: %w", filepath.Join(runDir, "run.json"), err)
	}
	return rec, runDir, nil
}

// Show prints a stored run's summary, steps and checks, and hashes its
// evidence files again. It returns an *ExitError with ExitFailed when the run
// failed or a file no longer matches the hash in run.json.
func Show(dir, id string, out io.Writer) error {
	rec, runDir, err := loadRecord(dir, id)
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "browse: run %s against %s\n", rec.ID, rec.URL)
	if rec.RerunOf != "" {
		fmt.Fprintf(out, "rerun of %s\n", rec.RerunOf)
	}
	fmt.Fprintf(out, "started %s, took %s, unslop %s, %s\n", rec.Started.Format("2006-01-02 15:04:05 UTC"), rec.Finished.Sub(rec.Started).Round(100*time.Millisecond), rec.Unslop, rec.Chrome)
	switch {
	case rec.Git.Head == "":
		fmt.Fprintln(out, "git: no commit yet")
	case rec.Git.Dirty:
		fmt.Fprintf(out, "git: %s with uncommitted changes (git diff HEAD sha256:%s)\n", rec.Git.Head, rec.Git.DiffSHA256)
	default:
		fmt.Fprintf(out, "git: %s, clean\n", rec.Git.Head)
	}
	changed := 0
	for _, vp := range rec.Viewports {
		printViewport(out, vp)
		names := make([]string, 0, len(vp.Files))
		for name := range vp.Files {
			names = append(names, name)
		}
		slices.Sort(names)
		for _, name := range names {
			data, err := os.ReadFile(filepath.Join(runDir, vp.Name, name))
			switch {
			case err != nil:
				fmt.Fprintf(out, "  CHANGED  %s/%s: %v\n", vp.Name, name, err)
				changed++
			case sha256Hex(data) != vp.Files[name]:
				fmt.Fprintf(out, "  CHANGED  %s/%s: sha256 is now %s, run.json says %s\n", vp.Name, name, sha256Hex(data), vp.Files[name])
				changed++
			}
		}
	}
	fmt.Fprintf(out, "evidence: %s\n", runDir)
	if changed > 0 {
		return exitError(ExitFailed, "%d evidence files changed since the run; don't trust this evidence", changed)
	}
	if !rec.Passed {
		return exitError(ExitFailed, "the run failed")
	}
	fmt.Fprintln(out, "browse: passed")
	return nil
}
