package markdown

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"

	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/harness"
)

func Test(self *testing.T) {
	harness.Validate(
		self,
		func(gs *goldsmith.Goldsmith) {
			gs.Chain(NewWithGoldmark(goldmark.New(
				goldmark.WithExtensions(extension.GFM, extension.Typographer, extension.DefinitionList),
				goldmark.WithParserOptions(parser.WithAutoHeadingID()),
				goldmark.WithRendererOptions(html.WithUnsafe()),
			)))
		},
	)
}

func TestNilProcessorReturnsError(t *testing.T) {
	if err := NewWithGoldmark(nil).Initialize(new(goldsmith.Context)); err == nil {
		t.Fatal("nil Markdown processor was accepted")
	}
}

func TestDefaultConfiguration(t *testing.T) {
	root := t.TempDir()
	source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(source, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	input := "# Main Title\n\n<span class=\"raw\">raw</span>\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n~~gone~~ \"quoted\"\n"
	if err := os.WriteFile(filepath.Join(source, "dir", "post.markdown"), []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}

	var gs goldsmith.Goldsmith
	if errs := gs.Begin(source).Chain(New()).End(target); len(errs) > 0 {
		t.Fatal(errs)
	}
	if _, err := os.Stat(filepath.Join(target, "dir", "post.markdown")); !os.IsNotExist(err) {
		t.Fatalf("markdown source was written to output: %v", err)
	}
	output, err := os.ReadFile(filepath.Join(target, "dir", "post.html"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		`<h1 id="main-title">`,
		`<span class="raw">raw</span>`,
		`<table>`,
		`<del>gone</del>`,
		`&ldquo;quoted&rdquo;`,
	} {
		if !strings.Contains(string(output), want) {
			t.Errorf("output does not contain %q:\n%s", want, output)
		}
	}
}
