package frontmatter

import (
	"reflect"
	"strings"
	"testing"

	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/harness"
	"go.foosoft.net/goldsmith/plugins/layout"
)

func Test(self *testing.T) {
	harness.Validate(
		self,
		func(gs *goldsmith.Goldsmith) {
			gs.
				Chain(New()).
				Chain(layout.New())
		},
	)
}

func TestParse(t *testing.T) {
	longLine := strings.Repeat("x", 128*1024)
	for _, tc := range []struct {
		name  string
		input string
		meta  map[string]interface{}
		body  string
	}{
		{"no front matter", "body without a newline", map[string]interface{}{}, "body without a newline"},
		{"no front matter with CRLF", "first\r\nsecond\r\n", map[string]interface{}{}, "first\r\nsecond\r\n"},
		{"line longer than scanner buffers", longLine, map[string]interface{}{}, longLine},
		{"YAML with CRLF", "---\r\nTitle: test\r\n---\r\nbody", map[string]interface{}{"Title": "test"}, "body"},
		{"YAML in HTML comment", "<!-- ---\nTitle: test\n--- -->\nbody", map[string]interface{}{"Title": "test"}, "body"},
		{"TOML", "+++\nCount = 3\n+++\nbody", map[string]interface{}{"Count": int64(3)}, "body"},
		{"JSON in HTML comment", "<!-- {\n\"Title\": \"test\"\n} -->\nbody", map[string]interface{}{"Title": "test"}, "body"},
		{
			"nested JSON",
			"{\n\"Nested\": {\n\"Values\": [1, 2]\n}\n}\nbody",
			map[string]interface{}{"Nested": map[string]interface{}{"Values": []interface{}{1.0, 2.0}}},
			"body",
		},
		{
			"JSON strings containing brackets and escaped quotes",
			"{\n\"Title\": \"a \\\" { [\"\n}\nbody",
			map[string]interface{}{"Title": `a " { [`},
			"body",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			meta, body, err := parse(strings.NewReader(tc.input))
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(meta, tc.meta) {
				t.Errorf("got metadata %#v, want %#v", meta, tc.meta)
			}
			if body.String() != tc.body {
				t.Errorf("got body %q, want %q", body.String(), tc.body)
			}
		})
	}
}

func TestParseErrors(t *testing.T) {
	for _, input := range []string{
		"---\nTitle: test\nbody",
		"{\n\"Title\": {\n}",
		"---\nTitle: [unclosed\n---\n",
		"+++\nTitle = \n+++\n",
		"{\n\"Title\": \n}\n",
	} {
		if _, _, err := parse(strings.NewReader(input)); err == nil {
			t.Errorf("malformed front matter %q was accepted", input)
		}
	}
}
