package layout

import (
	"html/template"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/harness"
	"go.foosoft.net/goldsmith/plugins/frontmatter"
)

func Test(self *testing.T) {
	plugin := New().DefaultLayout("page")
	harness.Validate(
		self,
		func(gs *goldsmith.Goldsmith) {
			gs.
				Chain(frontmatter.New()).
				Chain(plugin)
		},
	)
}

func TestUppercaseExtensions(t *testing.T) {
	context := new(goldsmith.Context)
	plugin := New().DefaultLayout("page")
	if err := plugin.Initialize(context); err != nil {
		t.Fatal(err)
	}

	page, err := context.CreateFileFromReader("PAGE.HTML", strings.NewReader("content"))
	if err != nil {
		t.Fatal(err)
	}
	templateFile, err := context.CreateFileFromReader("PAGE.GOHTML", strings.NewReader(`{{define "page"}}{{.}}{{end}}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := plugin.Process(context, page); err != nil {
		t.Fatal(err)
	}
	if err := plugin.Process(context, templateFile); err != nil {
		t.Fatal(err)
	}
	if len(plugin.inputFiles) != 1 || len(plugin.templateFiles) != 1 {
		t.Fatalf("uppercase extensions were not classified: %d inputs, %d templates", len(plugin.inputFiles), len(plugin.templateFiles))
	}
}

func TestLayoutBuilds(t *testing.T) {
	const templates = `{{define "page"}}<p>{{shout .Props.Title}}</p>{{.Props.Content}}{{end}}`
	helpers := template.FuncMap{"shout": strings.ToUpper}

	for _, tc := range []struct {
		name    string
		page    string
		want    string
		wantErr string
	}{
		{
			name: "helpers are available to templates",
			page: "+++\nLayout = \"page\"\nTitle = \"hello\"\n+++\n<b>body</b>",
			want: "<p>HELLO</p><b>body</b>",
		},
		{
			name: "page without a layout passes through",
			page: "+++\nTitle = \"hello\"\n+++\n<b>body</b>",
			want: "<b>body</b>",
		},
		{
			name:    "unknown layout is an error",
			page:    "+++\nLayout = \"missing\"\n+++\n",
			wantErr: "missing",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			source, target := filepath.Join(root, "source"), filepath.Join(root, "target")
			if err := os.Mkdir(source, 0o755); err != nil {
				t.Fatal(err)
			}
			for path, content := range map[string]string{"index.html": tc.page, "layout.gohtml": templates} {
				if err := os.WriteFile(filepath.Join(source, path), []byte(content), 0o644); err != nil {
					t.Fatal(err)
				}
			}

			var gs goldsmith.Goldsmith
			errs := gs.Begin(source).Chain(frontmatter.New()).Chain(New().Helpers(helpers)).End(target)
			if tc.wantErr != "" {
				if len(errs) == 0 || !strings.Contains(errs[0].Error(), tc.wantErr) {
					t.Fatalf("got errors %v, want %q", errs, tc.wantErr)
				}
				return
			}
			if len(errs) > 0 {
				t.Fatal(errs)
			}
			output, err := os.ReadFile(filepath.Join(target, "index.html"))
			if err != nil {
				t.Fatal(err)
			}
			if got := strings.TrimSpace(string(output)); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
			if _, err := os.Stat(filepath.Join(target, "layout.gohtml")); !os.IsNotExist(err) {
				t.Fatalf("template file was written to output: %v", err)
			}
		})
	}
}
