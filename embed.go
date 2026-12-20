// Package unslop holds the files the unslop CLI installs into other repos.
//
// They're embedded so the binary is self-contained. The "all:" prefix matters:
// without it, go:embed silently skips dotfiles like .claude/ and .github/.
package unslop

import (
	"embed"
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

//go:embed all:template
var templateFS embed.FS

//go:embed all:stacks
var stacksFS embed.FS

//go:embed install-assets/constitution.md
var Constitution string

//go:embed install-assets/legacy
var legacyFS embed.FS

// Template returns the harness files, rooted at the template folder.
func Template() fs.FS {
	sub, err := fs.Sub(templateFS, "template")
	if err != nil {
		panic(err) // only possible if the embed directive above is wrong
	}
	return sub
}

// Legacy returns what releases v0.1.0 to v0.3.0 installed, which
// `unslop update` needs to migrate their repos: index.tsv, and files/ named by
// git blob hash. scripts/gen-legacy.sh generated it from the release tags.
func Legacy() fs.FS {
	sub, err := fs.Sub(legacyFS, "install-assets/legacy")
	if err != nil {
		panic(err) // only possible if the embed directive above is wrong
	}
	return sub
}

// StackNames lists the stacks `unslop init --stack` accepts: the folders in
// stacks/. The .md files next to them are notes for people.
func StackNames() []string {
	entries, err := stacksFS.ReadDir("stacks")
	if err != nil {
		panic(err) // only possible if the embed directive above is wrong
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	return names
}

// Stack returns a stack's files, rooted at its folder. Each one replaces the
// template file at the same path.
func Stack(name string) (fs.FS, error) {
	names := StackNames()
	if !slices.Contains(names, name) {
		return nil, fmt.Errorf("unknown stack %q (valid: %s)", name, strings.Join(names, ", "))
	}
	return fs.Sub(stacksFS, "stacks/"+name)
}
