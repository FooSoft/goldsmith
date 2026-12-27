package goldsmith

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCreateFileRejectsUnsafePaths(t *testing.T) {
	context := &Context{}
	if _, err := context.CreateFileFromReader("file.txt", nil); err == nil {
		t.Fatal("CreateFileFromReader unexpectedly accepted a nil reader")
	}
	absPath := filepath.Join(t.TempDir(), "file.txt")
	for _, path := range []string{"", ".", "..", "../outside.txt", "safe/../../outside.txt", absPath} {
		if _, err := context.CreateFileFromReader(path, strings.NewReader("data")); err == nil {
			t.Errorf("CreateFileFromReader(%q) unexpectedly succeeded", path)
		}
	}

	file, err := context.CreateFileFromReader("safe/file.txt", strings.NewReader("data"))
	if err != nil {
		t.Fatalf("CreateFileFromReader returned an error for a safe path: %v", err)
	}
	if err := file.Rename("../outside.txt"); err == nil {
		t.Fatal("Rename unexpectedly accepted a path outside the output root")
	}
	if file.Path() != "safe/file.txt" {
		t.Fatalf("Rename changed the path after failing: %q", file.Path())
	}
}

func TestCreateFileNormalizesPaths(t *testing.T) {
	context := &Context{}
	file, err := context.CreateFileFromReader("safe/../file.txt", strings.NewReader("data"))
	if err != nil {
		t.Fatal(err)
	}
	if file.Path() != "file.txt" {
		t.Fatalf("created file path was not normalized: %q", file.Path())
	}

	if err := file.Rename("dir/./renamed.txt"); err != nil {
		t.Fatal(err)
	}
	if file.Path() != "dir/renamed.txt" {
		t.Fatalf("renamed file path was not normalized: %q", file.Path())
	}
}

type completionPlugin struct {
	complete chan struct{}
}

func (*completionPlugin) Name() string { return "completion" }

func (plugin *completionPlugin) Finalize(context *Context) error {
	close(plugin.complete)
	return nil
}

type failingInitializerPlugin struct{}

func (*failingInitializerPlugin) Name() string { return "failing-initializer" }

func (*failingInitializerPlugin) Initialize(context *Context) error {
	return errors.New("initialization failed")
}

func TestInitializerErrorDrainsUpstream(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "input.txt"), []byte("input"), 0o644); err != nil {
		t.Fatal(err)
	}

	completion := &completionPlugin{complete: make(chan struct{})}
	var gs Goldsmith
	errs := gs.Begin(sourceDir).
		Chain(completion).
		Chain(new(failingInitializerPlugin)).
		End(filepath.Join(root, "target"))
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "initialization failed") {
		t.Fatalf("expected an initialization error, got %v", errs)
	}
	select {
	case <-completion.complete:
	default:
		t.Fatal("End returned before upstream finalization completed")
	}
}

func TestExporterReportsDirectoryAtFilePath(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	targetDir := filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(targetDir, "input.txt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "input.txt"), []byte("input"), 0o644); err != nil {
		t.Fatal(err)
	}
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(targetDir, "input.txt"), future, future); err != nil {
		t.Fatal(err)
	}

	var gs Goldsmith
	errs := gs.Begin(sourceDir).End(targetDir)
	if len(errs) == 0 || !strings.Contains(errs[0].Error(), "input.txt") {
		t.Fatalf("expected an exporter error, got %v", errs)
	}
}

func TestExporterUsesLastDuplicatePath(t *testing.T) {
	context := new(Context)
	first, err := context.CreateFileFromReader("file.txt", strings.NewReader("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := context.CreateFileFromReader("file.txt", strings.NewReader("other"))
	if err != nil {
		t.Fatal(err)
	}

	exporter := &fileExporter{targetDir: t.TempDir()}
	if err := exporter.Initialize(context); err != nil {
		t.Fatal(err)
	}
	defer exporter.Finalize(context)
	if err := exporter.Process(context, first); err != nil {
		t.Fatal(err)
	}
	if err := exporter.Process(context, second); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(exporter.targetDir, "file.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "other" {
		t.Fatalf("got output %q, want the final duplicate", data)
	}
}

func TestExporterSkipsOnlyUpToDateOutput(t *testing.T) {
	for _, tc := range []struct {
		name       string
		existing   string
		targetTime time.Duration
		want       string
	}{
		{"newer output with same size is kept", "stale!!", time.Hour, "stale!!"},
		{"older output is replaced", "stale!!", -time.Hour, "current"},
		{"newer output with wrong size is replaced", "wrong size", time.Hour, "current"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			sourceDir := filepath.Join(root, "source")
			targetDir := filepath.Join(root, "target")
			for _, dir := range []string{sourceDir, targetDir} {
				if err := os.Mkdir(dir, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.WriteFile(filepath.Join(sourceDir, "file.txt"), []byte("current"), 0o644); err != nil {
				t.Fatal(err)
			}
			targetPath := filepath.Join(targetDir, "file.txt")
			if err := os.WriteFile(targetPath, []byte(tc.existing), 0o644); err != nil {
				t.Fatal(err)
			}
			targetTime := time.Now().Add(tc.targetTime)
			if err := os.Chtimes(targetPath, targetTime, targetTime); err != nil {
				t.Fatal(err)
			}

			var gs Goldsmith
			if errs := gs.Begin(sourceDir).End(targetDir); len(errs) > 0 {
				t.Fatal(errs)
			}
			if data, err := os.ReadFile(targetPath); err != nil || string(data) != tc.want {
				t.Fatalf("got output %q (%v), want %q", data, err, tc.want)
			}
		})
	}
}

func TestExporterClean(t *testing.T) {
	writeFiles := func(t *testing.T, dir string, files map[string]string) {
		t.Helper()
		for name, content := range files {
			path := filepath.Join(dir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	exists := func(t *testing.T, path string) bool {
		t.Helper()
		_, err := os.Stat(path)
		if err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		return err == nil
	}

	t.Run("removes only stale entries", func(t *testing.T) {
		root := t.TempDir()
		sourceDir := filepath.Join(root, "source")
		targetDir := filepath.Join(root, "target")
		writeFiles(t, sourceDir, map[string]string{"keep/current.txt": "current"})
		writeFiles(t, targetDir, map[string]string{
			"keep/stale.txt":       "stale sibling",
			"stale/nested/old.txt": "stale directory",
		})

		gs := Goldsmith{}
		if errs := gs.Begin(sourceDir).End(targetDir); len(errs) > 0 {
			t.Fatal(errs)
		}
		if !exists(t, filepath.Join(targetDir, "keep", "stale.txt")) {
			t.Fatal("build without Clean removed existing output")
		}

		gs = Goldsmith{Clean: true}
		if errs := gs.Begin(sourceDir).End(targetDir); len(errs) > 0 {
			t.Fatal(errs)
		}
		if data, err := os.ReadFile(filepath.Join(targetDir, "keep", "current.txt")); err != nil || string(data) != "current" {
			t.Fatalf("current output was not preserved: %q, %v", data, err)
		}
		for _, stale := range []string{filepath.Join("keep", "stale.txt"), "stale"} {
			if exists(t, filepath.Join(targetDir, stale)) {
				t.Errorf("stale output %s was not removed", stale)
			}
		}
	})

	t.Run("empty build removes all output", func(t *testing.T) {
		root := t.TempDir()
		sourceDir := filepath.Join(root, "source")
		targetDir := filepath.Join(root, "target")
		if err := os.Mkdir(sourceDir, 0o755); err != nil {
			t.Fatal(err)
		}
		writeFiles(t, targetDir, map[string]string{"old/file.txt": "old"})

		gs := Goldsmith{Clean: true}
		if errs := gs.Begin(sourceDir).End(targetDir); len(errs) > 0 {
			t.Fatal(errs)
		}
		if entries, err := os.ReadDir(targetDir); err != nil || len(entries) != 0 {
			t.Fatalf("target was not emptied: %v, %v", entries, err)
		}
	})

	t.Run("empty build tolerates missing target", func(t *testing.T) {
		root := t.TempDir()
		sourceDir := filepath.Join(root, "source")
		targetDir := filepath.Join(root, "target")
		if err := os.Mkdir(sourceDir, 0o755); err != nil {
			t.Fatal(err)
		}

		gs := Goldsmith{Clean: true}
		if errs := gs.Begin(sourceDir).End(targetDir); len(errs) > 0 {
			t.Fatal(errs)
		}
		if exists(t, targetDir) {
			t.Fatal("empty build created the target directory")
		}
	})
}

func TestExporterPreservesExistingFileAfterReadError(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "target")
	if err := os.Mkdir(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	targetPath := filepath.Join(targetDir, "file.txt")
	if err := os.WriteFile(targetPath, []byte("existing"), 0o644); err != nil {
		t.Fatal(err)
	}
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(targetPath, past, past); err != nil {
		t.Fatal(err)
	}

	dataPath := filepath.Join(root, "data.txt")
	if err := os.WriteFile(dataPath, []byte("replacement"), 0o644); err != nil {
		t.Fatal(err)
	}
	context := new(Context)
	file, err := context.CreateFileFromAsset("file.txt", dataPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(dataPath); err != nil {
		t.Fatal(err)
	}

	exporter := &fileExporter{targetDir: targetDir}
	if err := exporter.Initialize(context); err != nil {
		t.Fatal(err)
	}
	defer exporter.Finalize(context)
	if err := exporter.Process(context, file); err == nil {
		t.Fatal("export unexpectedly succeeded after its input was removed")
	}
	data, err := os.ReadFile(targetPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "existing" {
		t.Fatalf("existing output was changed to %q", data)
	}
}

func TestExporterDoesNotFollowEscapingSymlink(t *testing.T) {
	root := t.TempDir()
	targetDir := filepath.Join(root, "target")
	outsideDir := filepath.Join(root, "outside")
	if err := os.Mkdir(targetDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(outsideDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outsideDir, filepath.Join(targetDir, "escape")); err != nil {
		t.Skipf("cannot create symlink: %v", err)
	}

	context := new(Context)
	file, err := context.CreateFileFromReader("escape/file.txt", strings.NewReader("content"))
	if err != nil {
		t.Fatal(err)
	}
	exporter := &fileExporter{targetDir: targetDir}
	if err := exporter.Initialize(context); err != nil {
		t.Fatal(err)
	}
	defer exporter.Finalize(context)
	if err := exporter.Process(context, file); err == nil {
		t.Fatal("export unexpectedly followed a symlink outside its target root")
	}
	if _, err := os.Stat(filepath.Join(outsideDir, "file.txt")); !os.IsNotExist(err) {
		t.Fatalf("file was written outside the target root: %v", err)
	}
}

func TestEndRejectsOverlappingDirectories(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	if err := os.Mkdir(sourceDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "input.txt"), []byte("input"), 0o644); err != nil {
		t.Fatal(err)
	}

	var gs Goldsmith
	errs := gs.Begin(sourceDir).End(filepath.Join(sourceDir, "output"))
	if len(errs) != 1 || !strings.Contains(errs[0].Error(), "directories overlap") {
		t.Fatalf("expected an overlapping-directory error, got %v", errs)
	}
	if _, err := os.Stat(filepath.Join(sourceDir, "output")); !os.IsNotExist(err) {
		t.Fatalf("overlapping output directory was created: %v", err)
	}
}

func TestEndBeforeBeginReturnsError(t *testing.T) {
	var gs Goldsmith
	if errs := gs.End(t.TempDir()); len(errs) != 1 || !strings.Contains(errs[0].Error(), "Begin") {
		t.Fatalf("expected a missing-Begin error, got %v", errs)
	}
}

func TestValidateBuildDirectories(t *testing.T) {
	root := t.TempDir()
	site := filepath.Join(root, "site")
	if err := os.Mkdir(site, 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	hasLink := os.Symlink(site, link) == nil
	t.Chdir(root)

	for _, tc := range []struct {
		name                     string
		source, target, cache    string
		wantOverlap, needSymlink bool
	}{
		{name: "siblings sharing a name prefix", source: site, target: site + "-out", cache: site + "-cache"},
		{name: "same directory", source: site, target: site, wantOverlap: true},
		{name: "source inside target", source: filepath.Join(site, "src"), target: site, wantOverlap: true},
		{name: "equivalent relative path", source: "site", target: site, wantOverlap: true},
		{name: "cache inside target", source: site, target: filepath.Join(root, "out"), cache: filepath.Join(root, "out", "cache"), wantOverlap: true},
		{name: "target through symlink into source", source: site, target: filepath.Join(link, "out"), wantOverlap: true, needSymlink: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.needSymlink && !hasLink {
				t.Skip("cannot create symlink")
			}
			err := validateBuildDirectories(tc.source, tc.target, tc.cache)
			if gotOverlap := err != nil && strings.Contains(err.Error(), "overlap"); gotOverlap != tc.wantOverlap {
				t.Fatalf("got error %v, want overlap %t", err, tc.wantOverlap)
			}
		})
	}
}

func TestChainMisusePanics(t *testing.T) {
	begun := func() *Goldsmith { return new(Goldsmith).Begin(t.TempDir()) }
	for _, tc := range []struct {
		name string
		want string
		call func()
	}{
		{"Chain before Begin", "Begin must be called", func() { new(Goldsmith).Chain(new(failingProcessorPlugin)) }},
		{"FilterPush before Begin", "Begin must be called", func() { new(Goldsmith).FilterPush(onlyPath("file")) }},
		{"FilterPop before Begin", "Begin must be called", func() { new(Goldsmith).FilterPop() }},
		{"nil plugin", "plugin cannot be nil", func() { begun().Chain(nil) }},
		{"nil filter", "filter cannot be nil", func() { begun().FilterPush(nil) }},
		{"unbalanced FilterPop", "empty filter stack", func() { begun().FilterPop() }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				if msg, _ := recover().(string); !strings.Contains(msg, tc.want) {
					t.Fatalf("got panic %q, want %q", msg, tc.want)
				}
			}()
			tc.call()
		})
	}
}

func TestFailedBuildDoesNotCleanExistingOutput(t *testing.T) {
	root := t.TempDir()
	sourceDir := filepath.Join(root, "source")
	targetDir := filepath.Join(root, "target")
	for _, dir := range []string{sourceDir, targetDir} {
		if err := os.Mkdir(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(sourceDir, "input.txt"), []byte("input"), 0o644); err != nil {
		t.Fatal(err)
	}
	existing := filepath.Join(targetDir, "existing.txt")
	if err := os.WriteFile(existing, []byte("previous build"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, plugin := range []Plugin{new(failingInitializerPlugin), new(failingProcessorPlugin)} {
		gs := Goldsmith{Clean: true}
		if errs := gs.Begin(sourceDir).Chain(plugin).End(targetDir); len(errs) != 1 {
			t.Fatalf("expected build error, got %v", errs)
		}
		if data, err := os.ReadFile(existing); err != nil || string(data) != "previous build" {
			t.Fatalf("failed build removed existing output: %q, %v", data, err)
		}
	}
}

type failingProcessorPlugin struct{}

func (*failingProcessorPlugin) Name() string { return "failing-processor" }

func (*failingProcessorPlugin) Process(context *Context, file *File) error {
	context.DispatchFile(file)
	return errors.New("processing failed")
}
