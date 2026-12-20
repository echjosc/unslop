package install

import (
	"errors"
	"fmt"
	"slices"
	"strings"
)

// unslopPinKey is the mise.toml tool that pins unslop itself.
const unslopPinKey = "github:echjosc/unslop"

// miseFile is a mise.toml split into lines, with where its [tools] keys are.
type miseFile struct {
	lines    []string
	keys     []string          // [tools] keys in file order
	keyLines map[string]int    // key -> line number
	values   map[string]string // key -> value
	lastTool int               // last key line in [tools], or its header
}

// readMiseFile reads a mise.toml's [tools] table line by line. Like
// miseTools, it fails on any [tools] line it can't read, and when there's no
// [tools] table at all.
func readMiseFile(content []byte) (miseFile, error) {
	file := miseFile{
		lines:    strings.Split(string(content), "\n"),
		keyLines: map[string]int{},
		values:   map[string]string{},
		lastTool: -1,
	}
	inTools := false
	for i, line := range file.lines {
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || strings.HasPrefix(trimmed, "#"):
			continue
		case strings.HasPrefix(trimmed, "["):
			if inTools = trimmed == "[tools]"; inTools {
				file.lastTool = i
			}
			continue
		case !inTools:
			continue
		}
		key, value, err := miseToolLine(trimmed)
		if err != nil {
			return file, err
		}
		if _, ok := file.values[key]; ok {
			return file, fmt.Errorf("[tools] defines %s twice", key)
		}
		file.keys = append(file.keys, key)
		file.keyLines[key], file.values[key], file.lastTool = i, value, i
	}
	if file.lastTool == -1 {
		return file, errors.New("no [tools] table")
	}
	return file, nil
}

// mergeMise brings unslop's [tools] keys in newContent into the project's
// mise.toml: it adds missing keys, removes keys unslop dropped while they
// still hold the value unslop wrote (base), and sets the unslop pin to the
// version in newContent. It never changes another value the project set.
// merged is nil when nothing needs to change; changes lists each edit.
func mergeMise(local, newContent []byte, base map[string]string) (merged []byte, changes []string, err error) {
	have, err := readMiseFile(local)
	if err != nil {
		return nil, nil, err
	}
	want, err := readMiseFile(newContent)
	if err != nil {
		return nil, nil, fmt.Errorf("unslop's mise.toml: %w", err)
	}
	lines := slices.Clone(have.lines)
	var added []string
	for _, key := range want.keys {
		value := want.values[key]
		localValue, ok := have.values[key]
		switch {
		case !ok:
			added = append(added, want.lines[want.keyLines[key]])
			changes = append(changes, fmt.Sprintf("+ %q = %q", key, value))
		case key == unslopPinKey && localValue != value:
			i := have.keyLines[key]
			before, after, _ := strings.Cut(lines[i], "=")
			lines[i] = before + "=" + strings.Replace(after, `"`+localValue+`"`, `"`+value+`"`, 1)
			changes = append(changes, fmt.Sprintf("~ %q = %q (was %q)", key, value, localValue))
		}
	}
	removed := map[int]bool{}
	for _, key := range have.keys {
		baseValue, wrote := base[key]
		_, ships := want.values[key]
		// A development build ships no pin, so the one a release wrote stays.
		if !wrote || ships || key == unslopPinKey || have.values[key] != baseValue {
			continue
		}
		removed[have.keyLines[key]] = true
		changes = append(changes, fmt.Sprintf("- %q = %q", key, baseValue))
	}
	if len(changes) == 0 {
		return nil, nil, nil
	}

	var out []string
	for i, line := range lines {
		if !removed[i] {
			out = append(out, line)
		}
		if i == have.lastTool {
			out = append(out, added...)
		}
	}
	return []byte(strings.Join(out, "\n")), changes, nil
}
