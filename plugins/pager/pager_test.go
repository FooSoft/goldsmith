package pager

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/harness"
	"go.foosoft.net/goldsmith/plugins/collection"
	"go.foosoft.net/goldsmith/plugins/frontmatter"
	"go.foosoft.net/goldsmith/plugins/layout"
)

func Test(self *testing.T) {
	lister := func(file *goldsmith.File) interface{} {
		if groupsRaw, ok := file.Prop("Groups"); ok {
			if groups, ok := groupsRaw.(map[string][]*goldsmith.File); ok {
				if group, ok := groups["group"]; ok {
					return group
				}
			}
		}

		return nil
	}
	plugin := New(lister).ItemsPerPage(4)

	harness.Validate(
		self,
		func(gs *goldsmith.Goldsmith) {
			gs.
				Chain(frontmatter.New()).
				Chain(collection.New()).
				Chain(plugin).
				Chain(layout.New())
		},
	)
}

func TestErrors(t *testing.T) {
	list := func(*goldsmith.File) interface{} { return []string{"item"} }
	for _, tc := range []struct {
		name   string
		page   string
		plugin *Pager
		want   string
	}{
		{"zero items per page", "", New(list).ItemsPerPage(0), "items per page"},
		{"nil lister", "", New(nil), "lister cannot be nil"},
		{"nil namer", "", New(list).Namer(nil), "namer cannot be nil"},
		{"non-boolean enable setting", "PagerEnable: yes please", New(list), "invalid pager enable setting"},
		{"lister returns a non-slice", "PagerEnable: true", New(func(*goldsmith.File) interface{} { return 42 }), "invalid slice"},
		{"lister returns nil", "PagerEnable: true", New(func(*goldsmith.File) interface{} { return nil }), "invalid slice"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			sourceDir := filepath.Join(root, "source")
			if err := os.Mkdir(sourceDir, 0o755); err != nil {
				t.Fatal(err)
			}
			content := "---\n" + tc.page + "\n---\n"
			if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}

			gs := new(goldsmith.Goldsmith)
			errs := gs.Begin(sourceDir).Chain(frontmatter.New()).Chain(tc.plugin).End(filepath.Join(root, "target"))
			if len(errs) == 0 || !strings.Contains(errs[0].Error(), tc.want) {
				t.Fatalf("got errors %v, want %q", errs, tc.want)
			}
		})
	}
}

func TestSliceCropRejectsOutOfBoundsRange(t *testing.T) {
	if _, err := sliceCrop([]string{"item"}, 0, 2); err == nil {
		t.Fatal("sliceCrop unexpectedly accepted an out-of-bounds range")
	}
}

func TestEmptyListKeepsOriginalPage(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	targetDir := filepath.Join(root, "target")
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nPagerEnable: true\n---\nempty"
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	gs := new(goldsmith.Goldsmith)
	errs := gs.Begin(sourceDir).
		Chain(frontmatter.New()).
		Chain(New(func(*goldsmith.File) interface{} { return []string{} })).
		End(targetDir)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	data, err := os.ReadFile(filepath.Join(targetDir, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "empty" {
		t.Fatalf("got %q, want %q", data, "empty")
	}
}

func TestGeneratedPages(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	targetDir := filepath.Join(root, "target")
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nPagerEnable: true\nKept: kept\nDropped: dropped\n---\nsame content"
	if err := os.WriteFile(filepath.Join(sourceDir, "index.html"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	namer := func(path string, index int) string { return fmt.Sprintf("page/%d/%s", index, path) }
	recorder := &propsRecorder{props: make(map[string]goldsmith.FileProps)}
	gs := new(goldsmith.Goldsmith)
	errs := gs.Begin(sourceDir).
		Chain(frontmatter.New()).
		Chain(New(func(*goldsmith.File) interface{} { return []int{1, 2, 3} }).
			ItemsPerPage(2).
			Namer(namer).
			InheritedKeys("Kept")).
		Chain(recorder).
		End(targetDir)
	if len(errs) > 0 {
		t.Fatal(errs)
	}

	for _, tc := range []struct {
		path        string
		items       []int
		wantDropped bool
	}{
		{"index.html", []int{1, 2}, true},
		{"page/2/index.html", []int{3}, false},
	} {
		data, err := os.ReadFile(filepath.Join(targetDir, filepath.FromSlash(tc.path)))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != "same content" {
			t.Errorf("%s contains %q, want %q", tc.path, data, "same content")
		}

		props := recorder.props[tc.path]
		index, _ := props["Pager"].(Index)
		if !index.Paged || len(index.AllPages) != 2 || !slices.Equal(index.CurrPage.Items.([]int), tc.items) {
			t.Errorf("%s has pager index %+v, want items %v of 2 pages", tc.path, index, tc.items)
		}
		if props["Kept"] != "kept" {
			t.Errorf("%s did not inherit Kept: %v", tc.path, props)
		}
		if _, dropped := props["Dropped"]; dropped != tc.wantDropped {
			t.Errorf("%s has Dropped = %t, want %t", tc.path, dropped, tc.wantDropped)
		}
	}
	if len(recorder.props) != 2 {
		t.Errorf("got pages %v, want 2", recorder.props)
	}
}

type propsRecorder struct {
	mutex sync.Mutex
	props map[string]goldsmith.FileProps
}

func (*propsRecorder) Name() string { return "props-recorder" }

func (self *propsRecorder) Process(context *goldsmith.Context, file *goldsmith.File) error {
	self.mutex.Lock()
	self.props[file.Path()] = file.Props()
	self.mutex.Unlock()
	context.DispatchFile(file)
	return nil
}
