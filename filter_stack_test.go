package goldsmith

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestFilterScopesAndPassthrough(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	first := new(filterRecorder)
	second := &filterRecorder{filter: onlyPath("b.txt")}
	third := new(filterRecorder)
	var gs Goldsmith
	errs := gs.Begin(source).
		FilterPush(onlyPath("a.txt")).Chain(first).FilterPop().
		FilterPush(onlyPath("b.txt")).Chain(second).FilterPop().
		Chain(third).End(target)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	for _, tc := range []struct {
		plugin *filterRecorder
		want   []string
	}{
		{first, []string{"a.txt"}},
		{second, []string{"b.txt"}},
		{third, []string{"a.txt", "b.txt"}},
	} {
		slices.Sort(tc.plugin.files)
		if !slices.Equal(tc.plugin.files, tc.want) {
			t.Errorf("processed %v, want %v", tc.plugin.files, tc.want)
		}
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		data, err := os.ReadFile(filepath.Join(target, name))
		if err != nil || string(data) != name {
			t.Errorf("passthrough output %s: %q, %v", name, data, err)
		}
	}
}

// Files created inside a filter scope did not exist when the filter was
// pushed, so the filter must not hide them from later plugins in that scope.
func TestFilterScopeDoesNotApplyToGeneratedFiles(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
	if err := os.Mkdir(source, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"a.txt", "b.txt"} {
		if err := os.WriteFile(filepath.Join(source, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	recorder := new(filterRecorder)
	var gs Goldsmith
	errs := gs.Begin(source).
		FilterPush(onlyPath("a.txt")).Chain(fileGenerator("gen.txt")).Chain(recorder).FilterPop().
		End(target)
	if len(errs) > 0 {
		t.Fatal(errs)
	}
	slices.Sort(recorder.files)
	if want := []string{"a.txt", "gen.txt"}; !slices.Equal(recorder.files, want) {
		t.Errorf("processed %v, want %v", recorder.files, want)
	}
}

type fileGenerator string

func (fileGenerator) Name() string { return "file-generator" }

func (g fileGenerator) Finalize(context *Context) error {
	file, err := context.CreateFileFromReader(string(g), strings.NewReader(string(g)))
	if err != nil {
		return err
	}
	context.DispatchFile(file)
	return nil
}

type onlyPath string

func (onlyPath) Name() string { return "only-path" }

func (p onlyPath) Accept(file *File) bool { return file.Path() == string(p) }

type filterRecorder struct {
	filter Filter
	files  []string
}

func (*filterRecorder) Name() string { return "filter-recorder" }

func (p *filterRecorder) Initialize(context *Context) error {
	context.Threads(1)
	if p.filter != nil {
		context.Filter(p.filter)
	}
	return nil
}

func (p *filterRecorder) Process(context *Context, file *File) error {
	p.files = append(p.files, file.Path())
	context.DispatchFile(file)
	return nil
}
