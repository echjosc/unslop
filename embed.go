// Package unslop holds the files the unslop CLI installs into other repos.
//
// They're embedded so the binary is self-contained. The "all:" prefix matters:
// without it, go:embed silently skips dotfiles like .claude/ and .github/.
package unslop

import (
	"embed"
	"io/fs"
)

//go:embed all:template
var templateFS embed.FS

//go:embed install-assets/constitution.md
var Constitution string

// Template returns the harness files, rooted at the template folder.
func Template() fs.FS {
	sub, err := fs.Sub(templateFS, "template")
	if err != nil {
		panic(err) // only possible if the embed directive above is wrong
	}
	return sub
}
