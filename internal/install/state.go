package install

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

// normalizedHash hashes content as unslop compares it: CRLF becomes LF and
// the file ends in exactly one newline, so an editor dropping or adding a
// final newline doesn't count as an edit.
func normalizedHash(content []byte) string {
	normalized := bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	normalized = append(bytes.TrimRight(normalized, "\n"), '\n')
	sum := sha256.Sum256(normalized)
	return "sha256:" + hex.EncodeToString(sum[:])
}

// The unslop block in AGENTS.md: unslop's rules sit between these marker
// lines, and everything outside them is the project's.
const (
	agentsBlockStart = "<!-- unslop:start"
	agentsBlockEnd   = "<!-- unslop:end -->"
	agentsBlockKey   = "AGENTS.md#unslop" // its key in the manifest's files
)

// agentsBlock returns the lines between AGENTS.md's unslop markers. Missing,
// duplicated or out-of-order markers are an error.
func agentsBlock(content []byte) ([]byte, error) {
	lines := strings.Split(strings.ReplaceAll(string(content), "\r\n", "\n"), "\n")
	start, end, err := agentsMarkers(lines)
	if err != nil {
		return nil, err
	}
	return []byte(strings.Join(lines[start+1:end], "\n") + "\n"), nil
}

// agentsMarkers finds the line numbers of AGENTS.md's start and end markers.
func agentsMarkers(lines []string) (start, end int, err error) {
	start, end = -1, -1
	for i, line := range lines {
		switch {
		case strings.HasPrefix(line, agentsBlockStart):
			if start != -1 {
				return 0, 0, fmt.Errorf("more than one %s marker", agentsBlockStart)
			}
			start = i
		case line == agentsBlockEnd:
			if end != -1 {
				return 0, 0, fmt.Errorf("more than one %s marker", agentsBlockEnd)
			}
			end = i
		}
	}
	if start == -1 || end == -1 || end < start {
		return 0, 0, fmt.Errorf("needs one %s line followed by one %s line", agentsBlockStart, agentsBlockEnd)
	}
	return start, end, nil
}

// record notes in the manifest a harness file that unslop wrote, or found
// already identical: owned and seeded files by hash, AGENTS.md by the hash
// of its unslop block, settings.json and mise.toml by the entries they hold.
// Unclassified paths aren't recorded.
func (m *manifest) record(rel string, content []byte) error {
	switch {
	case classes[rel] == owned || classes[rel] == seeded:
		m.Files[rel] = normalizedHash(content)
	case rel == "AGENTS.md":
		block, err := agentsBlock(content)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		m.Files[agentsBlockKey] = normalizedHash(block)
	case rel == ".claude/settings.json":
		entries, err := settingsEntries(content)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		m.Settings = entries
	case rel == "mise.toml":
		tools, err := miseTools(content)
		if err != nil {
			return fmt.Errorf("%s: %w", rel, err)
		}
		m.Mise = tools
	}
	return nil
}

// settingsEntries lists the entries of a settings.json that unslop owns:
// every allow and deny rule, and each Stop hook by its command.
func settingsEntries(content []byte) (map[string][]string, error) {
	var settings struct {
		Permissions struct {
			Allow []string `json:"allow"`
			Deny  []string `json:"deny"`
		} `json:"permissions"`
		Hooks struct {
			Stop []struct {
				Hooks []struct {
					Command string `json:"command"`
				} `json:"hooks"`
			} `json:"Stop"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(content, &settings); err != nil {
		return nil, err
	}
	var stop []string
	for _, matcher := range settings.Hooks.Stop {
		for _, hook := range matcher.Hooks {
			stop = append(stop, hook.Command)
		}
	}
	return map[string][]string{
		"permissions.allow": settings.Permissions.Allow,
		"permissions.deny":  settings.Permissions.Deny,
		"hooks.Stop":        stop,
	}, nil
}

// miseTools reads the keys and values in a mise.toml's [tools] table. It
// understands the `key = "value"  # comment` lines unslop writes and returns
// an error for any other line in [tools].
func miseTools(content []byte) (map[string]string, error) {
	tools := map[string]string{}
	inTools := false
	for _, line := range strings.Split(string(content), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case line == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "["):
			inTools = line == "[tools]"
			continue
		case !inTools:
			continue
		}
		key, value, err := miseToolLine(line)
		if err != nil {
			return nil, err
		}
		if _, ok := tools[key]; ok {
			return nil, fmt.Errorf("[tools] defines %s twice", key)
		}
		tools[key] = value
	}
	return tools, nil
}

// miseToolLine splits one `key = "value"  # comment` line. The key may be
// quoted, as in "pipx:specify-cli".
func miseToolLine(line string) (key, value string, err error) {
	rawKey, rest, found := strings.Cut(line, "=")
	if !found {
		return "", "", fmt.Errorf("can't read [tools] line %q", line)
	}
	key = strings.TrimSpace(rawKey)
	if strings.HasPrefix(key, `"`) {
		if key, err = strconv.Unquote(key); err != nil {
			return "", "", fmt.Errorf("can't read [tools] key in %q", line)
		}
	}
	quoted, ok := strings.CutPrefix(strings.TrimSpace(rest), `"`)
	if !ok {
		return "", "", fmt.Errorf("can't read [tools] value in %q: only quoted strings are supported", line)
	}
	value, after, found := strings.Cut(quoted, `"`)
	after = strings.TrimSpace(after)
	if !found || (after != "" && !strings.HasPrefix(after, "#")) {
		return "", "", fmt.Errorf("can't read [tools] value in %q", line)
	}
	return key, value, nil
}
