package breadcrumbs

import (
	"strings"
	"testing"

	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/harness"
	"go.foosoft.net/goldsmith/plugins/frontmatter"
	"go.foosoft.net/goldsmith/plugins/layout"
)

func Test(self *testing.T) {
	plugin := New()
	harness.Validate(
		self,
		func(gs *goldsmith.Goldsmith) {
			gs.
				Chain(frontmatter.New()).
				Chain(plugin).
				Chain(layout.New())
		},
	)
}

func TestInvalidHierarchyReturnsError(t *testing.T) {
	type page struct{ path, name, parent string }
	for _, tc := range []struct {
		name  string
		pages []page
		want  string
	}{
		{"cycle", []page{{"first.html", "first", "second"}, {"second.html", "second", "first"}}, "cycle"},
		{"undefined parent", []page{{"child.html", "child", "missing"}}, "undefined parent: missing"},
		{"duplicate name", []page{{"first.html", "same", ""}, {"second.html", "same", ""}}, "duplicate node: same"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			context := new(goldsmith.Context)
			plugin := New()
			if err := plugin.Initialize(context); err != nil {
				t.Fatal(err)
			}
			var err error
			for _, page := range tc.pages {
				file, createErr := context.CreateFileFromReader(page.path, strings.NewReader(page.path))
				if createErr != nil {
					t.Fatal(createErr)
				}
				file.SetProp("CrumbName", page.name)
				if page.parent != "" {
					file.SetProp("CrumbParent", page.parent)
				}
				if err = plugin.Process(context, file); err != nil {
					break
				}
			}
			if err == nil {
				err = plugin.Finalize(context)
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("got error %v, want %q", err, tc.want)
			}
		})
	}
}
