package install

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// UpdateOptions control one `unslop update` run. The stack, lite and Spec Kit
// settings come from the repo's .unslop.json.
type UpdateOptions struct {
	Target       string                           // repo to update
	DryRun       bool                             // report only, write nothing
	Force        bool                             // replace owned files and blocks that conflict
	Version      string                           // unslop version, recorded in .unslop.json
	Template     fs.FS                            // harness files, rooted at the template folder
	Stack        func(name string) (fs.FS, error) // looks up the stack .unslop.json records
	Constitution string                           // unslop constitution; TODO(RATIFICATION_DATE) is replaced
	Legacy       fs.FS                            // what releases v0.1.0 to v0.3.0 installed (unslop.Legacy)
	Out          io.Writer                        // progress output
	Styles       Styles                           // optional colors for Out
	Now          func() time.Time
}

// UpdateResult counts what an update did, or would do in a dry run.
type UpdateResult struct {
	Changed, Merged, Migrated, Kept, Same, Conflicts int
}

// What update does with one file.
type updateAction string

const (
	updateAdd      updateAction = "add"
	updateSame     updateAction = "same"
	updateReplace  updateAction = "replace"
	updateMerge    updateAction = "merge"
	updateKeep     updateAction = "keep"
	updateMigrate  updateAction = "migrate"
	updateRemove   updateAction = "remove"
	updateConflict updateAction = "conflict"
)

// updateStep is the plan for one file.
type updateStep struct {
	rel       string
	action    updateAction
	content   []byte   // written for add, replace, merge and migrate; for a conflict, the .unslop-new file
	note      string   // shown after the path
	details   []string // shown under the path
	forceable bool     // --force resolves this conflict by writing content (or removing the file)

	key      string              // manifest files key, when recorded by hash
	hash     string              // recorded under key unless empty
	settings map[string][]string // recorded entries, for settings.json
	mise     map[string]string   // recorded tools, for mise.toml
}

// writes reports whether applying the step changes the file.
func (s updateStep) writes() bool {
	return s.action == updateAdd || s.action == updateReplace || s.action == updateMerge || s.action == updateMigrate || s.action == updateRemove
}

// Update upgrades the harness in a repo unslop already installed. It
// replaces unslop's files, merges its entries into shared ones, leaves the
// project's alone, and changes nothing if any of unslop's files conflict.
func Update(opts UpdateOptions) (UpdateResult, error) {
	var res UpdateResult
	if opts.Now == nil {
		opts.Now = time.Now
	}
	info, err := os.Stat(opts.Target)
	if err != nil || !info.IsDir() {
		return res, fmt.Errorf("target directory not found: %s", opts.Target)
	}
	target, err := filepath.Abs(opts.Target)
	if err != nil {
		return res, err
	}
	if !opts.DryRun {
		if out, err := runIn(target, "git", "rev-parse", "--is-inside-work-tree"); err != nil {
			return res, fmt.Errorf("%s isn't in a git repository, so update can't check for uncommitted changes or be undone with git: %s", target, strings.TrimSpace(out))
		}
	}
	old, err := loadManifest(target)
	if err != nil {
		return res, err
	}
	if newerRelease(old.Version, opts.Version) {
		return res, fmt.Errorf("unslop %s installed this repo, which is newer than this unslop (%s); install %s or later to update", old.Version, opts.Version, old.Version)
	}

	install := Options{Template: opts.Template, Lite: old.Lite, Version: opts.Version}
	if old.Stack != "" {
		if install.Stack, err = opts.Stack(old.Stack); err != nil {
			return res, err
		}
	}
	var legacy *legacyTable
	if old.Files == nil {
		table, err := loadLegacy(opts.Legacy)
		if err != nil {
			return res, err
		}
		if old, err = legacyBase(table, target, old); err != nil {
			return res, err
		}
		legacy = &table
	}
	steps, err := planUpdate(opts, install, target, old, legacy)
	if err != nil {
		return res, err
	}
	if opts.Force {
		for i, s := range steps {
			if s.action == updateConflict && s.forceable {
				steps[i].action, steps[i].details = updateReplace, nil
				steps[i].note = "(your edits replaced: --force)"
				if s.content == nil {
					steps[i].action = updateRemove
				}
			}
		}
	}

	printUpdateHeading(opts, target, old, legacy != nil)
	for _, s := range steps {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(s.rel)) + ".unslop-new"); err == nil {
			opts.updateLine("warning", opts.Styles.Warn, s.rel+".unslop-new is left over from an earlier run: merge it or delete it")
		}
	}
	slices.SortStableFunc(steps, func(a, b updateStep) int { return updateGroup(a.action) - updateGroup(b.action) })
	for _, s := range steps {
		printUpdateStep(opts, s)
		switch s.action {
		case updateAdd, updateReplace, updateRemove:
			res.Changed++
		case updateMerge:
			res.Merged++
		case updateMigrate:
			res.Migrated++
		case updateSame:
			res.Same++
		case updateKeep:
			res.Kept++
		case updateConflict:
			res.Conflicts++
		}
	}

	if res.Conflicts > 0 {
		if !opts.DryRun {
			for _, s := range steps {
				if s.action == updateConflict && s.content != nil {
					dest := filepath.Join(target, filepath.FromSlash(s.rel)) + ".unslop-new"
					if err := writeFile(dest, s.content, fileMode(s.rel)); err != nil {
						return res, err
					}
				}
			}
		}
		printUpdateSummary(opts, res, old, steps)
		return res, fmt.Errorf("%d %s: nothing was updated", res.Conflicts, plural(res.Conflicts, "conflict", "conflicts"))
	}
	if opts.DryRun {
		printUpdateSummary(opts, res, old, steps)
		return res, nil
	}

	manifestPath := filepath.Join(target, ManifestFile)
	newManifest, err := encodeManifest(updatedManifest(opts, old, steps))
	if err != nil {
		return res, err
	}
	currentManifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return res, err
	}
	manifestChanges := !bytes.Equal(currentManifest, newManifest)
	if err := requireCommitted(target, steps, manifestChanges); err != nil {
		return res, err
	}
	for _, s := range steps {
		dest := filepath.Join(target, filepath.FromSlash(s.rel))
		switch s.action {
		case updateAdd, updateReplace, updateMerge, updateMigrate:
			if err := writeFile(dest, s.content, fileMode(s.rel)); err != nil {
				return res, err
			}
		case updateRemove:
			if err := os.Remove(dest); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return res, err
			}
		}
	}
	if manifestChanges {
		if err := os.WriteFile(manifestPath, newManifest, 0o644); err != nil {
			return res, err
		}
	}
	printUpdateSummary(opts, res, old, steps)
	return res, nil
}

func loadManifest(target string) (manifest, error) {
	var m manifest
	data, err := os.ReadFile(filepath.Join(target, ManifestFile))
	if errors.Is(err, fs.ErrNotExist) {
		return m, fmt.Errorf("no %s in %s: unslop isn't installed here, so run unslop init", ManifestFile, target)
	} else if err != nil {
		return m, err
	}
	if err := json.Unmarshal(data, &m); err != nil {
		return m, fmt.Errorf("%s: %w", ManifestFile, err)
	}
	return m, nil
}

// newerRelease reports whether release version a is newer than release
// version b. A development build is never newer, and may update anything.
func newerRelease(a, b string) bool {
	if !releaseVersion.MatchString(a) || !releaseVersion.MatchString(b) {
		return false
	}
	pa := strings.Split(strings.TrimPrefix(a, "v"), ".")
	pb := strings.Split(strings.TrimPrefix(b, "v"), ".")
	for i := range pa {
		na, _ := strconv.Atoi(pa[i]) // releaseVersion guarantees digits
		nb, _ := strconv.Atoi(pb[i])
		if na != nb {
			return na > nb
		}
	}
	return false
}

// planUpdate decides what happens to every file unslop ships or recorded.
// legacy is set for a repo a legacy release installed, whose AGENTS.md and
// Justfile need a one-time migration.
func planUpdate(opts UpdateOptions, install Options, target string, old manifest, legacy *legacyTable) ([]updateStep, error) {
	files, err := harnessFiles(install)
	if err != nil {
		return nil, err
	}
	newContents := map[string][]byte{}
	for _, file := range files {
		if newContents[file.rel], err = fs.ReadFile(file.source, file.rel); err != nil {
			return nil, err
		}
		if file.rel == "mise.toml" {
			newContents[file.rel], _ = pinUnslop(newContents[file.rel], opts.Version)
		}
	}
	var steps []updateStep
	locals := map[string][]byte{}
	for _, file := range files {
		rel := file.rel
		newContent := newContents[rel]
		local, readErr := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel)))
		exists := readErr == nil
		if readErr != nil && !errors.Is(readErr, fs.ErrNotExist) {
			return nil, readErr
		}
		locals[rel] = local
		var s updateStep
		switch {
		case rel == "AGENTS.md" && legacy != nil && exists && !bytes.Contains(local, []byte(agentsBlockStart)):
			s, err = planLegacyAgents(*legacy, old.Stack, newContent, local)
		case rel == "Justfile" && legacy != nil && exists && !bytes.Contains(local, []byte(justfileImport)) &&
			normalizedHash(local) != normalizedHash(newContent):
			s, err = planLegacyJustfile(*legacy, old.Stack, newContent, newContents[recipesPath], local)
		case rel == "AGENTS.md":
			s, err = planAgents(newContent, local, exists, old.Files[agentsBlockKey])
		case rel == ".claude/settings.json":
			s, err = planSettings(newContent, local, exists, old.Settings)
		case rel == "mise.toml":
			s, err = planMise(newContent, local, exists, old.Mise)
		case classes[rel] == owned || classes[rel] == seeded:
			s = planHashed(rel, classes[rel], newContent, local, exists, old.Files[rel])
		default:
			err = fmt.Errorf("%s has no ownership class", rel)
		}
		if err != nil {
			return nil, err
		}
		if rel == "CLAUDE.md" && s.action == updateKeep && exists && !bytes.Contains(local, []byte("@AGENTS.md")) {
			s.details = append(s.details, "warning: it no longer contains @AGENTS.md, so Claude Code doesn't read AGENTS.md")
		}
		steps = append(steps, s)
	}
	warnAboutOverrides(steps, locals, newContents)
	if old.SpecKit {
		s, ok, err := planConstitution(opts, target, old.Files[constitutionPath])
		if err != nil {
			return nil, err
		}
		if ok {
			steps = append(steps, s)
		}
	}
	var recorded []string
	for rel := range old.Files {
		if _, shipped := newContents[rel]; rel != agentsBlockKey && rel != constitutionPath && !shipped {
			recorded = append(recorded, rel)
		}
	}
	slices.Sort(recorded)
	for _, rel := range recorded {
		s, ok, err := planRemoved(target, rel, old.Files[rel])
		if err != nil {
			return nil, err
		}
		if ok {
			steps = append(steps, s)
		}
	}
	return steps, nil
}

const (
	recipesPath    = ".unslop/recipes.just"
	justfileImport = "import '.unslop/recipes.just'"
)

// warnAboutOverrides adds a warning to the Justfile's step for each recipe it
// overrides whose unslop version this update replaces. The recipes.just on
// disk is the old version whenever its step is a replace.
func warnAboutOverrides(steps []updateStep, locals, newContents map[string][]byte) {
	recipes := slices.IndexFunc(steps, func(s updateStep) bool { return s.rel == recipesPath })
	justfile := slices.IndexFunc(steps, func(s updateStep) bool { return s.rel == "Justfile" })
	if recipes == -1 || justfile == -1 || steps[recipes].action != updateReplace || locals["Justfile"] == nil {
		return
	}
	warnings, err := overrideWarnings(locals["Justfile"], locals[recipesPath], newContents[recipesPath])
	if err != nil {
		warnings = []string{"warning: can't tell which of unslop's recipes it overrides: " + err.Error()}
	}
	steps[justfile].details = append(steps[justfile].details, warnings...)
}

// planLegacyAgents moves a legacy AGENTS.md to the marked layout, once. If
// the project changed unslop's own lines, it's a conflict: the proposed file
// goes to AGENTS.md.unslop-new, and --force writes it.
func planLegacyAgents(legacy legacyTable, stack string, newContent, local []byte) (updateStep, error) {
	versions, err := legacy.versions(stack, "AGENTS.md")
	if err != nil {
		return updateStep{}, err
	}
	newBlock, err := agentsBlock(newContent)
	if err != nil {
		return updateStep{}, fmt.Errorf("unslop's AGENTS.md: %w", err)
	}
	migrated, changed, err := migrateAgents(local, versions, newContent)
	if err != nil {
		return updateStep{}, fmt.Errorf("unslop's AGENTS.md: %w", err)
	}
	s := updateStep{rel: "AGENTS.md", key: agentsBlockKey, hash: normalizedHash(newBlock), content: migrated}
	if len(changed) == 0 {
		s.action, s.note = updateMigrate, "(one-time: your text moves outside the unslop block)"
		return s, nil
	}
	s.action, s.forceable = updateConflict, true
	s.details = []string{"you changed or removed these lines of unslop's, which now live between the unslop markers:"}
	for _, line := range changed {
		s.details = append(s.details, "  "+line)
	}
	s.details = append(s.details,
		"the rest is migrated in AGENTS.md.unslop-new: compare: git diff --no-index AGENTS.md{,.unslop-new}",
		"then either add your change as a rule of your own below the block there, replace AGENTS.md with it and rerun, or rerun with --force to use it as is")
	return s, nil
}

// planLegacyJustfile moves a legacy Justfile to the importing one, once,
// keeping the project's own recipes and variables as overrides. A Justfile it
// can't read is a conflict --force can't resolve, since the Justfile is the
// project's.
func planLegacyJustfile(legacy legacyTable, stack string, newContent, newRecipes, local []byte) (updateStep, error) {
	versions, err := legacy.versions(stack, "Justfile")
	if err != nil {
		return updateStep{}, err
	}
	s := updateStep{rel: "Justfile", key: "Justfile", hash: normalizedHash(newContent)}
	migrated, kept, err := migrateJustfile(local, versions, newContent, newRecipes)
	if err != nil {
		s.action, s.content = updateConflict, newContent
		s.details = []string{
			"can't read it: " + err.Error(),
			"Justfile.unslop-new is the new Justfile: add your own recipes below its import, replace Justfile with it, then rerun; --force can't fix this",
		}
		return s, nil
	}
	s.action, s.content = updateMigrate, migrated
	if len(kept) == 0 {
		s.note = "(one-time: every recipe now comes from .unslop/recipes.just; no overrides kept)"
		return s, nil
	}
	s.note = "(one-time: unslop's recipes now come from .unslop/recipes.just)"
	for _, item := range kept {
		s.details = append(s.details, "keeps your "+item)
	}
	return s, nil
}

// planHashed applies the decision table in docs/update.md to an owned or
// seeded file, using the hash unslop recorded when it wrote it (base).
func planHashed(rel string, class ownership, newContent, local []byte, exists bool, base string) updateStep {
	s := updateStep{rel: rel, key: rel, content: newContent, hash: normalizedHash(newContent)}
	switch {
	case !exists && class == seeded && base != "":
		s.action, s.hash, s.note = updateKeep, base, "(yours: you deleted it)"
	case !exists:
		s.action = updateAdd
	case normalizedHash(local) == s.hash:
		s.action = updateSame
	case normalizedHash(local) == base:
		s.action = updateReplace
		if class == seeded {
			s.note = "(unedited since install)"
		}
	case class == seeded:
		s.action, s.hash, s.note = updateKeep, base, "(yours)"
		if base != "" && base != normalizedHash(newContent) {
			s.note = "(yours; unslop's version changed)"
		}
	default:
		s = conflictStep(s, "edited since unslop wrote it")
	}
	return s
}

// conflictStep turns s into a conflict whose new version goes to
// <file>.unslop-new, which --force would write over the file instead.
func conflictStep(s updateStep, why string) updateStep {
	name := filepath.Base(s.rel)
	s.action, s.forceable = updateConflict, true
	s.note = ""
	s.details = []string{
		why + "; the new version is in " + name + ".unslop-new",
		"compare: git diff --no-index " + s.rel + "{,.unslop-new}",
		"then either move your change into a file of your own and rerun, or rerun with --force to replace it",
	}
	return s
}

// planAgents updates the unslop block in AGENTS.md and keeps the project's
// text around it. The recorded hash covers the block only.
func planAgents(newContent, local []byte, exists bool, base string) (updateStep, error) {
	newBlock, err := agentsBlock(newContent)
	if err != nil {
		return updateStep{}, fmt.Errorf("unslop's AGENTS.md: %w", err)
	}
	s := updateStep{rel: "AGENTS.md", key: agentsBlockKey, hash: normalizedHash(newBlock), content: newContent}
	if !exists {
		s.action = updateAdd
		return s, nil
	}
	localBlock, err := agentsBlock(local)
	if err != nil {
		s.action = updateConflict
		s.details = []string{
			"the unslop markers are broken: " + err.Error(),
			"fix them by hand (AGENTS.md.unslop-new has unslop's version), then rerun; --force can't fix this",
		}
		return s, nil
	}
	if s.content, err = spliceAgentsBlock(local, newContent); err != nil {
		return updateStep{}, err
	}
	switch normalizedHash(localBlock) {
	case s.hash:
		s.action = updateSame
	case base:
		s.action, s.note = updateReplace, "(the unslop block; your text around it is kept)"
	default:
		s = conflictStep(s, "the unslop block was edited since unslop wrote it")
	}
	return s, nil
}

// spliceAgentsBlock replaces the marker lines and everything between them in
// local with the ones in newContent.
func spliceAgentsBlock(local, newContent []byte) ([]byte, error) {
	localLines := strings.Split(strings.ReplaceAll(string(local), "\r\n", "\n"), "\n")
	newLines := strings.Split(string(newContent), "\n")
	localStart, localEnd, err := agentsMarkers(localLines)
	if err != nil {
		return nil, err
	}
	newStart, newEnd, err := agentsMarkers(newLines)
	if err != nil {
		return nil, err
	}
	lines := slices.Concat(localLines[:localStart], newLines[newStart:newEnd+1], localLines[localEnd+1:])
	return []byte(strings.Join(lines, "\n")), nil
}

// planSettings merges unslop's entries into settings.json.
func planSettings(newContent, local []byte, exists bool, base map[string][]string) (updateStep, error) {
	entries, err := settingsEntries(newContent)
	if err != nil {
		return updateStep{}, fmt.Errorf("unslop's settings.json: %w", err)
	}
	s := updateStep{rel: ".claude/settings.json", content: newContent, settings: entries}
	if !exists {
		s.action = updateAdd
		return s, nil
	}
	merged, change, err := mergeSettings(local, newContent, base)
	if err != nil {
		s.action = updateConflict
		s.details = []string{"can't merge it: " + err.Error(), "fix it by hand, then rerun; --force can't fix this"}
		return s, nil
	}
	if change.adopted > 0 {
		s.note = fmt.Sprintf("(%d of your entries are now unslop's)", change.adopted)
	}
	if change.empty() {
		s.action = updateSame
		return s, nil
	}
	s.action, s.content = updateMerge, merged
	for _, place := range settingsPlaces {
		for _, entry := range change.add[place] {
			s.details = append(s.details, "+ "+place+"  "+entry)
		}
		for _, entry := range change.remove[place] {
			s.details = append(s.details, "- "+place+"  "+entry)
		}
	}
	return s, nil
}

// planMise merges unslop's [tools] keys into mise.toml.
func planMise(newContent, local []byte, exists bool, base map[string]string) (updateStep, error) {
	tools, err := miseTools(newContent)
	if err != nil {
		return updateStep{}, fmt.Errorf("unslop's mise.toml: %w", err)
	}
	s := updateStep{rel: "mise.toml", content: newContent, mise: tools}
	if !exists {
		s.action = updateAdd
		return s, nil
	}
	merged, changes, err := mergeMise(local, newContent, base)
	switch {
	case err != nil:
		s.action = updateConflict
		s.details = []string{"can't merge it: " + err.Error(), "fix it by hand, then rerun; --force can't fix this"}
	case merged == nil:
		s.action = updateSame
	default:
		s.action, s.content, s.details = updateMerge, merged, changes
	}
	return s, nil
}

var ratifiedDate = regexp.MustCompile(`\*\*Ratified\*\*: ([0-9]{4}-[0-9]{2}-[0-9]{2})`)

// planConstitution updates the Spec Kit constitution, keeping its Ratified
// date and setting Last Amended to today only if the text changed. ok is
// false when the repo has no constitution.
func planConstitution(opts UpdateOptions, target, base string) (s updateStep, ok bool, err error) {
	local, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(constitutionPath)))
	if errors.Is(err, fs.ErrNotExist) {
		return s, false, nil
	} else if err != nil {
		return s, false, err
	}
	s = updateStep{rel: constitutionPath, key: constitutionPath}
	if withoutDateLine(string(local)) == withoutDateLine(opts.Constitution) {
		s.action, s.content, s.hash = updateSame, local, normalizedHash(local)
		return s, true, nil
	}
	today := opts.Now().Format("2006-01-02")
	ratified := today
	if match := ratifiedDate.FindSubmatch(local); match != nil {
		ratified = string(match[1])
	}
	rendered := strings.Replace(opts.Constitution, "TODO(RATIFICATION_DATE)", ratified, 1)
	rendered = strings.ReplaceAll(rendered, "TODO(RATIFICATION_DATE)", today)
	s.content, s.hash = []byte(rendered), normalizedHash([]byte(rendered))
	if normalizedHash(local) == base || bytes.Contains(local, []byte("[PROJECT_NAME]")) { // or Spec Kit's blank one
		s.action = updateReplace
		return s, true, nil
	}
	return conflictStep(s, "edited since unslop wrote it"), true, nil
}

// planRemoved handles a file unslop recorded but no longer ships. An owned
// file is removed if unedited; anything else is left to the project and
// dropped from the record. ok is false when there's nothing to report.
func planRemoved(target, rel, base string) (s updateStep, ok bool, err error) {
	local, err := os.ReadFile(filepath.Join(target, filepath.FromSlash(rel)))
	if errors.Is(err, fs.ErrNotExist) {
		return s, false, nil
	} else if err != nil {
		return s, false, err
	}
	s = updateStep{rel: rel}
	switch {
	case classes[rel] != owned:
		s.action, s.note = updateKeep, "(yours: unslop no longer ships it)"
	case normalizedHash(local) == base:
		s.action, s.note = updateRemove, "(unslop no longer ships it)"
	default:
		s.action, s.forceable = updateConflict, true
		s.details = []string{
			"edited since unslop wrote it, and unslop no longer ships it",
			"move your change into a file of your own and delete it, or rerun with --force to delete it",
		}
	}
	return s, true, nil
}

// requireCommitted refuses to update when a file update would write has
// uncommitted changes, so that afterwards git diff is exactly the update.
// .unslop.json counts only when its content would change, so rerunning
// after an uncommitted update is a no-op rather than a refusal.
func requireCommitted(target string, steps []updateStep, manifestChanges bool) error {
	var paths []string
	if manifestChanges {
		paths = append(paths, ManifestFile)
	}
	for _, s := range steps {
		if s.writes() {
			paths = append(paths, s.rel)
		}
	}
	if len(paths) == 0 {
		return nil // git status with no paths would check the whole tree
	}
	out, err := runIn(target, "git", append([]string{"status", "--porcelain", "--"}, paths...)...)
	if err != nil {
		return fmt.Errorf("git status failed:\n%s", out)
	}
	if strings.TrimSpace(out) != "" {
		return fmt.Errorf("these files have uncommitted changes, and update would write them:\n%s\ncommit them first, then rerun", strings.TrimRight(out, "\n"))
	}
	return nil
}

// updatedManifest records what this update leaves unslop owning.
func updatedManifest(opts UpdateOptions, old manifest, steps []updateStep) manifest {
	m := manifest{Version: opts.Version, SpecKit: old.SpecKit, Lite: old.Lite, Stack: old.Stack, Files: map[string]string{}}
	if hash, ok := old.Files[constitutionPath]; ok {
		m.Files[constitutionPath] = hash // replaced below if the constitution was planned
	}
	for _, s := range steps {
		if s.action == updateRemove {
			continue
		}
		if s.key != "" && s.hash != "" {
			m.Files[s.key] = s.hash
		}
		if s.settings != nil {
			m.Settings = s.settings
		}
		if s.mise != nil {
			m.Mise = s.mise
		}
	}
	return m
}

// updateGroup orders the output so what needs a human comes last.
func updateGroup(action updateAction) int {
	switch action {
	case updateMerge:
		return 1
	case updateKeep:
		return 2
	case updateMigrate:
		return 3
	case updateConflict:
		return 4
	}
	return 0
}

func (opts UpdateOptions) updateLine(label string, style Style, msg string) {
	fmt.Fprintf(opts.Out, "  %s %s\n", style.render(fmt.Sprintf("%-8s", label)), msg)
}

func printUpdateHeading(opts UpdateOptions, target string, old manifest, legacy bool) {
	if opts.DryRun {
		fmt.Fprintf(opts.Out, "%s %s\n", opts.Styles.Heading.render("unslop: update dry run for"), target+" (nothing will be written)")
	} else {
		fmt.Fprintf(opts.Out, "%s %s\n", opts.Styles.Heading.render("unslop: updating"), target)
	}
	details := []string{displayVersion(old.Version) + " -> " + displayVersion(opts.Version)}
	if old.Stack != "" {
		details = append(details, "stack "+old.Stack)
	}
	if old.Lite {
		details = append(details, "lite")
	}
	if old.SpecKit {
		details = append(details, "Spec Kit")
	}
	fmt.Fprintf(opts.Out, "        %s\n\n", strings.Join(details, ", "))
	if legacy {
		opts.updateLine("legacy", opts.Styles.Step, displayVersion(old.Version)+" recorded no file hashes, so files are compared with what v0.1.0 to v0.3.0 installed, and AGENTS.md and the Justfile move to the new layout once")
	}
	if !releaseVersion.MatchString(opts.Version) {
		opts.updateLine("unslop", opts.Styles.Warn, opts.Version+" is a development build: .unslop.json records it, and mise.toml's unslop pin is left as it is")
	}
}

func printUpdateStep(opts UpdateOptions, s updateStep) {
	style := opts.Styles.Add
	switch s.action {
	case updateSame:
		style = opts.Styles.Same
	case updateMerge, updateMigrate:
		style = opts.Styles.Merge
	case updateKeep:
		style = opts.Styles.Step
	case updateConflict:
		style = opts.Styles.Warn
	}
	msg := s.rel
	if s.note != "" {
		msg = fmt.Sprintf("%-38s %s", s.rel, s.note)
	}
	opts.updateLine(string(s.action), style, msg)
	for _, detail := range s.details {
		fmt.Fprintf(opts.Out, "           %s\n", detail)
	}
}

func printUpdateSummary(opts UpdateOptions, res UpdateResult, old manifest, steps []updateStep) {
	heading := opts.Styles.Heading.render("unslop:")
	if res.Conflicts > 0 {
		fmt.Fprintf(opts.Out, "\n%s %d %s, so nothing was updated.\n", heading, res.Conflicts, plural(res.Conflicts, "conflict", "conflicts"))
		if opts.DryRun {
			fmt.Fprintln(opts.Out, "  Without --dry-run, update writes each new version to <file>.unslop-new and changes nothing else.")
		}
		fmt.Fprintln(opts.Out, "  Resolve each conflict, then run unslop update again. Or commit your edits, then run unslop update --force to replace them: it refuses while they're uncommitted.")
		return
	}
	if opts.DryRun {
		fmt.Fprintf(opts.Out, "\n%s %d to replace, add or remove, %d to merge, %s%d yours, 0 conflicts\n", heading, res.Changed, res.Merged, migrations(res, "%s, "), res.Kept)
		if res.Migrated == 0 && res.Changed+res.Merged == 0 && old.Version == opts.Version {
			fmt.Fprintln(opts.Out, "  Already up to date.")
			return
		}
		if res.Migrated == 0 {
			fmt.Fprintln(opts.Out, "  Review the changes above, then run: unslop update")
			return
		}
		fmt.Fprintln(opts.Out, "  Review the changes above and the migrated files below, then run: unslop update")
		for _, s := range steps {
			if s.action == updateMigrate {
				fmt.Fprintf(opts.Out, "\n%s %s would become:\n%s\n", heading, s.rel, indent(string(s.content)))
			}
		}
		return
	}
	fmt.Fprintf(opts.Out, "\n%s %d replaced, added or removed, %d merged, %s%d yours\n", heading, res.Changed, res.Merged, migrations(res, "%s, "), res.Kept)
	if res.Changed+res.Merged == 0 && old.Version == opts.Version {
		fmt.Fprintln(opts.Out, "  Already up to date.")
		return
	}
	run := "just check"
	for _, s := range steps {
		if s.writes() && (s.rel == "mise.toml" || s.rel == ".unslop/recipes.just") {
			run = "just setup && just check"
		}
	}
	fmt.Fprintf(opts.Out, "  Next: %s, then commit, for example: owner: unslop update %s -> %s\n", run, displayVersion(old.Version), displayVersion(opts.Version))
}

// migrations formats how many one-time migrations there are with format, or
// returns "" when there are none.
func migrations(res UpdateResult, format string) string {
	if res.Migrated == 0 {
		return ""
	}
	return fmt.Sprintf(format, fmt.Sprintf("%d one-time %s", res.Migrated, plural(res.Migrated, "migration", "migrations")))
}

func displayVersion(version string) string {
	if releaseVersion.MatchString(version) {
		return strings.TrimPrefix(version, "v")
	}
	return version
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}
