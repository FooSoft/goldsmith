package collection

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

func TestCollectionAcceptsInterfaceSlice(t *testing.T) {
	context := new(goldsmith.Context)
	file, err := context.CreateFileFromReader("page.html", strings.NewReader("content"))
	if err != nil {
		t.Fatal(err)
	}
	file.SetProp("Collection", []interface{}{"first", "second"})

	plugin := New()
	if err := plugin.Process(context, file); err != nil {
		t.Fatal(err)
	}
	groups, ok := file.Props()["Groups"].(map[string][]*goldsmith.File)
	if !ok || len(groups["first"]) != 1 || len(groups["second"]) != 1 {
		t.Fatalf("collection groups were not populated: %#v", groups)
	}
}

func TestCollectionIgnoresDuplicateNames(t *testing.T) {
	context := new(goldsmith.Context)
	file, err := context.CreateFileFromReader("page.html", strings.NewReader("content"))
	if err != nil {
		t.Fatal(err)
	}
	file.SetProp("Collection", []string{"group", "group"})

	plugin := New()
	if err := plugin.Process(context, file); err != nil {
		t.Fatal(err)
	}
	if files := plugin.groups["group"]; len(files) != 1 {
		t.Fatalf("file was added to its collection %d times", len(files))
	}
}

func TestCollectionComparerOrdersGroups(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	for path, rank := range map[string]int{"a.html": 2, "b.html": 3, "c.html": 1} {
		content := fmt.Sprintf("+++\nCollection = \"group\"\nRank = %d\n+++\n", rank)
		if err := os.WriteFile(filepath.Join(source, path), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	byRank := func(i, j *goldsmith.File) bool {
		return i.Props()["Rank"].(int64) < j.Props()["Rank"].(int64)
	}
	recorder := new(groupRecorder)
	var gs goldsmith.Goldsmith
	errs := gs.Begin(source).
		Chain(frontmatter.New()).
		Chain(New().Comparer(byRank)).
		Chain(recorder).
		End(filepath.Join(root, "target"))
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	if want := []string{"c.html", "a.html", "b.html"}; !slices.Equal(recorder.paths, want) {
		t.Fatalf("group order %v, want %v", recorder.paths, want)
	}
}

type groupRecorder struct {
	once  sync.Once
	paths []string
}

func (*groupRecorder) Name() string { return "group-recorder" }

func (self *groupRecorder) Process(context *goldsmith.Context, file *goldsmith.File) error {
	self.once.Do(func() {
		for _, member := range file.Props()["Groups"].(map[string][]*goldsmith.File)["group"] {
			self.paths = append(self.paths, member.Path())
		}
	})
	context.DispatchFile(file)
	return nil
}
