package absolute

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PuerkitoBio/goquery"
	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/harness"
)

func Test(self *testing.T) {
	harness.Validate(
		self,
		func(gs *goldsmith.Goldsmith) {
			gs.Chain(New().BaseUrl("https://foosoft.net"))
		},
	)
}

func TestURLResolutionAndCacheConfiguration(t *testing.T) {
	root := t.TempDir()
	source := filepath.Join(root, "source")
	if err := os.MkdirAll(filepath.Join(source, "dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	input := `<a id="dir" href="../archive/">directory</a>
<a id="escaped" href="../a%2Fb/?q=a%20b#part">escaped</a>
<a id="fragment" href="#part">fragment</a>
<a id="query" href="?q=1">query</a>
<a id="root" href="/">root</a>
<a id="external" href="mailto:me@example.com">external</a>
<a id="protocol" href="//cdn.example.com/file.js">protocol-relative</a>
<img id="image" src="image.png" data-src="lazy.png"/>`
	if err := os.WriteFile(filepath.Join(source, "dir", "page #1.html"), []byte(input), 0o644); err != nil {
		t.Fatal(err)
	}

	// Each configuration reuses the same cache directory, so stale cached
	// output from a previous configuration would fail the checks below.
	for _, tc := range []struct {
		base       string
		attributes []string
	}{
		{base: ""},
		{base: "https://example.com/base%20dir/"},
		{base: "https://other.example/"},
		{base: "", attributes: []string{"data-src"}},
	} {
		gs := goldsmith.Goldsmith{CacheDir: filepath.Join(root, "cache")}
		target := filepath.Join(root, "target")
		plugin := New()
		if tc.base != "" {
			plugin.BaseUrl(tc.base)
		}
		rewritten := []string{"href", "src"}
		if tc.attributes != nil {
			plugin.Attributes(tc.attributes...)
			rewritten = tc.attributes
		}
		if errs := gs.Begin(source).Chain(plugin).End(target); len(errs) > 0 {
			t.Fatal(errs)
		}
		data, err := os.ReadFile(filepath.Join(target, "dir", "page #1.html"))
		if err != nil {
			t.Fatal(err)
		}
		doc, err := goquery.NewDocumentFromReader(strings.NewReader(string(data)))
		if err != nil {
			t.Fatal(err)
		}
		prefix := strings.TrimRight(tc.base, "/")
		for _, check := range []struct {
			id, attribute, original, resolved string
		}{
			{"dir", "href", "../archive/", "/archive/"},
			{"escaped", "href", "../a%2Fb/?q=a%20b#part", "/a%2Fb/?q=a%20b#part"},
			{"fragment", "href", "#part", "/dir/page%20%231.html#part"},
			{"query", "href", "?q=1", "/dir/page%20%231.html?q=1"},
			{"root", "href", "/", "/"},
			{"external", "href", "mailto:me@example.com", ""},
			{"protocol", "href", "//cdn.example.com/file.js", ""},
			{"image", "src", "image.png", "/dir/image.png"},
			{"image", "data-src", "lazy.png", "/dir/lazy.png"},
		} {
			want := check.original
			if check.resolved != "" && slices.Contains(rewritten, check.attribute) {
				want = prefix + check.resolved
			}
			if got := doc.Find("#"+check.id).AttrOr(check.attribute, ""); got != want {
				t.Errorf("base %q, attributes %q, %s[%s]: got %q, want %q", tc.base, rewritten, check.id, check.attribute, got, want)
			}
		}
	}
}

func TestInvalidBaseURLReturnsError(t *testing.T) {
	err := New().BaseUrl("https://example.com/%zz").Initialize(new(goldsmith.Context))
	if err == nil || !strings.Contains(err.Error(), "invalid base URL") {
		t.Fatalf("expected an invalid base URL error, got %v", err)
	}
}
