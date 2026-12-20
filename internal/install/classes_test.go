package install

import (
	"io/fs"
	"testing"

	"github.com/echjosc/unslop"
)

// Every file init installs needs an ownership class, or `unslop update`
// can't know whether it may replace it. This fails when a new template or
// stack file ships without an entry in classes.
func TestEveryTemplateAndStackFileHasAClass(t *testing.T) {
	sources := map[string]fs.FS{"template": unslop.Template()}
	for _, name := range unslop.StackNames() {
		stack, err := unslop.Stack(name)
		if err != nil {
			t.Fatal(err)
		}
		sources["stacks/"+name] = stack
	}
	for root, fsys := range sources {
		err := fs.WalkDir(fsys, ".", func(rel string, d fs.DirEntry, err error) error {
			if err == nil && !d.IsDir() && classes[rel] == "" {
				t.Errorf("%s/%s has no ownership class: add it to classes in classes.go", root, rel)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}
