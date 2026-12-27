package goldsmith

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestContextCacheIsolation(t *testing.T) {
	chain := &chainState{cache: &cache{baseDir: t.TempDir()}}
	newContext := func(name string, index int, key string) *Context {
		return (&Context{chain: chain, plugin: cachePluginName(name), index: index}).CacheKey(key)
	}
	context := newContext("first", 1, "config")
	input, err := context.CreateFileFromReader("input.txt", strings.NewReader("input"))
	if err != nil {
		t.Fatal(err)
	}
	output, err := context.CreateFileFromReader("output.txt", strings.NewReader("cached output"))
	if err != nil {
		t.Fatal(err)
	}
	output.SetProp("title", "not cached")
	context.filesOut = make(chan *File, 1)
	context.DispatchAndCacheFile(output, input)
	if got := <-context.filesOut; got != output {
		t.Fatal("did not dispatch output")
	}
	for _, tc := range []struct {
		name    string
		context *Context
		wantHit bool
	}{
		{"same configuration", newContext("first", 1, "config"), true},
		{"different name", newContext("second", 1, "config"), false},
		{"different position", newContext("first", 2, "config"), false},
		{"different configuration", newContext("first", 1, "other"), false},
		{"different plugin type", (&Context{chain: chain, plugin: otherCachePlugin{}, index: 1}).CacheKey("config"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cached := tc.context.RetrieveCachedFile(output.Path(), input)
			if (cached != nil) != tc.wantHit {
				t.Fatalf("cache hit = %t, want %t", cached != nil, tc.wantHit)
			}
			if cached == nil {
				return
			}
			data, err := io.ReadAll(cached)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != "cached output" {
				t.Fatalf("got %q", data)
			}
			if len(cached.Props()) != 0 {
				t.Fatal("cache unexpectedly included metadata")
			}
		})
	}
	input.modTime = input.modTime.Add(time.Second)
	if context.RetrieveCachedFile(output.Path(), input) != nil {
		t.Fatal("modified dependency hit cache")
	}
	if len(chain.errors) != 0 {
		t.Fatal(chain.errors)
	}
}

type cachePluginName string

func (p cachePluginName) Name() string { return string(p) }

type otherCachePlugin struct{}

func (otherCachePlugin) Name() string { return "first" }

func TestCacheRetrievalErrors(t *testing.T) {
	// A NUL byte produces a path error on every platform. Traversing a regular
	// file instead reports a missing path on Windows, which is a cache miss.
	broken := filepath.Join(t.TempDir(), "invalid\x00")
	context := &Context{chain: &chainState{cache: &cache{baseDir: broken}}, plugin: cachePluginName("test")}
	if context.RetrieveCachedFile("output.txt") != nil {
		t.Fatal("unexpected cached file")
	}
	if len(context.chain.errors) != 1 {
		t.Fatalf("expected one error, got %v", context.chain.errors)
	}
	var pathErr *os.PathError
	if !errors.As(context.chain.errors[0], &pathErr) {
		t.Fatalf("file error was not wrapped: %v", context.chain.errors)
	}
}

func TestBuildCachePath(t *testing.T) {
	cache := &cache{baseDir: t.TempDir()}
	input := func(path string, seconds, size int64) *File {
		return &File{relPath: path, modTime: time.Unix(seconds, 0), size: size}
	}
	// Inputs that differ only by path, modification time, or size exercise
	// every tie-breaker used to order dependencies.
	a1 := input("a.txt", 1, 1)
	a2 := input("a.txt", 1, 2)
	a3 := input("a.txt", 2, 1)
	b := input("b.txt", 1, 1)
	inputs := []*File{b, a3, a2, a1}

	path := func(t *testing.T, output string, inputs []*File, namespace string) string {
		t.Helper()
		result, err := cache.buildCachePath(output, inputs, namespace)
		if err != nil {
			t.Fatal(err)
		}
		return result
	}
	base := path(t, "dir/out.html", inputs, "ns")
	if inputs[0] != b || inputs[3] != a1 {
		t.Fatal("cache path generation reordered caller inputs")
	}
	if filepath.Dir(base) != cache.baseDir || filepath.Ext(base) != ".html" {
		t.Fatalf("cache path %q is not in the cache directory with the output extension", base)
	}

	for _, tc := range []struct {
		name      string
		output    string
		inputs    []*File
		namespace string
		same      bool
	}{
		{"dependency order", "dir/out.html", []*File{a1, a2, a3, b}, "ns", true},
		{"equivalent output path", "dir/./out.html", inputs, "ns", true},
		{"namespace", "dir/out.html", inputs, "other", false},
		{"output path", "dir/other.html", inputs, "ns", false},
		{"dependency path", "dir/out.html", []*File{input("c.txt", 1, 1), a3, a2, a1}, "ns", false},
		{"dependency modification time", "dir/out.html", []*File{input("b.txt", 9, 1), a3, a2, a1}, "ns", false},
		{"dependency size", "dir/out.html", []*File{input("b.txt", 1, 9), a3, a2, a1}, "ns", false},
		{"missing dependency", "dir/out.html", []*File{a3, a2, a1}, "ns", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if same := path(t, tc.output, tc.inputs, tc.namespace) == base; same != tc.same {
				t.Fatalf("cache path match = %t, want %t", same, tc.same)
			}
		})
	}

	if _, err := cache.buildCachePath("out.txt", []*File{a1, nil}, ""); err == nil {
		t.Error("nil cache dependency was accepted")
	}
	if _, err := cache.buildCachePath("../out.txt", nil, ""); err == nil {
		t.Error("cache path escaping the output root was accepted")
	}
}

func TestCacheStorePreservesFileOffset(t *testing.T) {
	context := new(Context)
	file, err := context.CreateFileFromReader("out.txt", strings.NewReader("output"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(3, io.SeekStart); err != nil {
		t.Fatal(err)
	}

	if err := (&cache{baseDir: t.TempDir()}).storeFile(file, nil, ""); err != nil {
		t.Fatal(err)
	}
	if offset, err := file.Seek(0, io.SeekCurrent); err != nil || offset != 3 {
		t.Fatalf("cache store left offset at %d with error %v", offset, err)
	}
}

type cacheWriterPlugin struct{}

func (*cacheWriterPlugin) Name() string { return "cache-writer" }

func (*cacheWriterPlugin) Process(context *Context, input *File) error {
	output, err := context.CreateFileFromReader(input.Path(), bytes.NewBufferString("output"))
	if err != nil {
		return err
	}
	context.DispatchAndCacheFile(output, input)
	return nil
}

func TestCacheWriteErrorsAreReported(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	targetDir := filepath.Join(root, "target")
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "input.txt"), []byte("input"), 0o644); err != nil {
		t.Fatal(err)
	}

	cachePath := filepath.Join(root, "not-a-directory")
	if err := os.WriteFile(cachePath, nil, 0o644); err != nil {
		t.Fatal(err)
	}

	gs := Goldsmith{CacheDir: cachePath}
	errs := gs.Begin(sourceDir).Chain(&cacheWriterPlugin{}).End(targetDir)
	if len(errs) == 0 || !strings.Contains(errs[0].Error(), "[cache@input.txt]") {
		t.Fatalf("expected a cache write error, got %v", errs)
	}
}
