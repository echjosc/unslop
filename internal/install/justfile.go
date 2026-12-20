package install

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

// justItem is one top-level item of a Justfile, as written.
type justItem struct {
	kind  string   // "recipe", "variable", "statement" (set, import, alias) or "comment"
	name  string   // a recipe's or variable's name
	lines []string // the item as written: doc comment, attributes, then the item
	key   string   // a recipe's parameters, dependencies and body, or a variable's value: what makes two equal
	deps  []string // a recipe's dependencies
}

var (
	justVariable  = regexp.MustCompile(`^(?:export\s+)?([A-Za-z_][A-Za-z0-9_-]*)\s*:=\s*(.*)$`)
	justRecipe    = regexp.MustCompile(`^@?([A-Za-z_][A-Za-z0-9_-]*)([^:=]*):(?:([^=].*))?$`)
	justStatement = regexp.MustCompile(`^(?:set|import|alias)\s`)
)

// parseJustfile splits a Justfile into variables, recipes, statements and
// standalone comments. It reads what unslop has shipped (doc comments,
// attributes, a header comment, indented bodies) and the statements the
// importing Justfile uses, and returns an error for anything else, such as
// modules or a multi-line expression, rather than guess.
func parseJustfile(content []byte) ([]justItem, error) {
	lines := contentLines(content)
	var items []justItem
	var pending []string // comments and attributes waiting for the item they describe
	hasAttribute := func() bool {
		return slices.ContainsFunc(pending, func(line string) bool { return strings.HasPrefix(line, "[") })
	}
	for i := 0; i < len(lines); i++ {
		line := lines[i]
		switch {
		case strings.TrimSpace(line) == "":
			if hasAttribute() {
				return nil, fmt.Errorf("line %d: a blank line after an attribute", i+1)
			}
			if len(pending) > 0 {
				items = append(items, justItem{kind: "comment", lines: pending})
				pending = nil
			}
		case strings.HasPrefix(line, "#") || strings.HasPrefix(line, "["):
			pending = append(pending, line)
		case strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t"):
			return nil, fmt.Errorf("line %d: an indented line outside a recipe", i+1)
		case justStatement.MatchString(line):
			items = append(items, justItem{kind: "statement", lines: append(pending, line), key: line})
			pending = nil
		case justVariable.MatchString(line):
			match := justVariable.FindStringSubmatch(line)
			value := strings.TrimSpace(match[2])
			if strings.HasSuffix(value, "\\") || strings.Count(value, "(") != strings.Count(value, ")") ||
				strings.Contains(value, "'''") || strings.Contains(value, `"""`) || strings.HasPrefix(value, "if ") {
				return nil, fmt.Errorf("line %d: %s looks like a multi-line expression, which update can't read", i+1, match[1])
			}
			items = append(items, justItem{kind: "variable", name: match[1], lines: append(pending, line), key: value})
			pending = nil
		case justRecipe.MatchString(line):
			match := justRecipe.FindStringSubmatch(line)
			item := justItem{kind: "recipe", name: match[1], lines: append(pending, line), deps: strings.Fields(match[3])}
			pending = nil
			body := []string{}
			for i+1 < len(lines) {
				next := lines[i+1]
				indented := strings.HasPrefix(next, " ") || strings.HasPrefix(next, "\t")
				if !indented && (strings.TrimSpace(next) != "" || !nextIsIndented(lines, i+1)) {
					break
				}
				i++
				item.lines = append(item.lines, next)
				body = append(body, strings.TrimSpace(next))
			}
			item.key = strings.Join(strings.Fields(match[2]), " ") + ":" + strings.Join(item.deps, " ") + "\n" + strings.Join(body, "\n")
			items = append(items, item)
		default:
			return nil, fmt.Errorf("line %d: can't read %q", i+1, line)
		}
	}
	if hasAttribute() {
		return nil, fmt.Errorf("an attribute at the end of the file")
	}
	if len(pending) > 0 {
		items = append(items, justItem{kind: "comment", lines: pending})
	}
	return items, nil
}

// nextIsIndented reports whether the first non-blank line after lines[i] is
// indented, which makes blank lines in between part of a recipe body.
func nextIsIndented(lines []string, i int) bool {
	for _, line := range lines[i+1:] {
		if strings.TrimSpace(line) != "" {
			return strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t")
		}
	}
	return false
}

// unslopBodyRecipe is the private name recipes.just gives the body of one of
// its recipes, so a project's override can depend on it.
func unslopBodyRecipe(name string) string {
	return "_unslop-" + name
}

// migrateJustfile turns a legacy Justfile, which holds every recipe itself,
// into the importing Justfile (newJustfile) plus the project's overrides. A
// recipe or variable equal to any legacy version's or to the new
// recipes.just's (ignoring doc comments and attributes) is dropped, since the
// import now provides it; anything else is kept below the import and
// described in kept.
func migrateJustfile(local []byte, legacyVersions [][]byte, newJustfile, newRecipes []byte) (migrated []byte, kept []string, err error) {
	items, err := parseJustfile(local)
	if err != nil {
		return nil, nil, err
	}
	known := map[string]bool{} // kind, name and key of every item unslop shipped
	knownNames := map[string]bool{}
	knownLines := map[string]bool{}
	for _, content := range append(slices.Clone(legacyVersions), newJustfile, newRecipes) {
		shipped, err := parseJustfile(content)
		if err != nil {
			return nil, nil, fmt.Errorf("unslop's Justfile: %w", err)
		}
		for _, item := range shipped {
			known[item.kind+" "+item.name+" "+item.key] = true
			knownNames[item.name] = true
			if strings.HasPrefix(item.name, "_unslop-") {
				known[item.kind+" "+strings.TrimPrefix(item.name, "_unslop-")+" "+item.key] = true
			}
		}
		for _, line := range contentLines(content) {
			knownLines[line] = true
		}
	}

	out := contentLines(newJustfile)
	for _, item := range items {
		switch item.kind {
		case "comment":
			if !slices.ContainsFunc(item.lines, func(line string) bool { return !knownLines[line] }) {
				continue
			}
		case "statement":
			if knownLines[item.key] {
				continue
			}
		default:
			if known[item.kind+" "+item.name+" "+item.key] {
				continue
			}
			if knownNames[item.name] {
				kept = append(kept, item.kind+" "+item.name+", which replaces unslop's")
			} else {
				kept = append(kept, item.kind+" "+item.name)
			}
		}
		out = append(out, "")
		out = append(out, item.lines...)
	}
	return []byte(strings.Join(out, "\n") + "\n"), kept, nil
}

// overrideWarnings names each recipe the project's Justfile defines that
// replaces one of unslop's whose version changed between oldRecipes and
// newRecipes. An override that depends on _unslop-<name> keeps getting
// unslop's steps, so it isn't named.
func overrideWarnings(justfile, oldRecipes, newRecipes []byte) ([]string, error) {
	project, err := parseJustfile(justfile)
	if err != nil {
		return nil, err
	}
	recipes := func(content []byte) (map[string]string, error) {
		items, err := parseJustfile(content)
		if err != nil {
			return nil, fmt.Errorf("unslop's recipes.just: %w", err)
		}
		keys := map[string]string{}
		for _, item := range items {
			if item.kind == "recipe" {
				keys[item.name] = item.key
			}
		}
		return keys, nil
	}
	oldKeys, err := recipes(oldRecipes)
	if err != nil {
		return nil, err
	}
	newKeys, err := recipes(newRecipes)
	if err != nil {
		return nil, err
	}
	var warnings []string
	for _, item := range project {
		name := item.name
		if item.kind != "recipe" || slices.Contains(item.deps, unslopBodyRecipe(name)) {
			continue
		}
		_, inOld := oldKeys[name]
		_, inNew := newKeys[name]
		if !inOld && !inNew {
			continue
		}
		if oldKeys[name] != newKeys[name] || oldKeys[unslopBodyRecipe(name)] != newKeys[unslopBodyRecipe(name)] {
			warnings = append(warnings, fmt.Sprintf("warning: your %s replaces unslop's, which changed in this release: compare it with unslop's in .unslop/recipes.just", name))
		}
	}
	return warnings, nil
}
