package wildcard

import (
	"strings"
	"testing"

	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/harness"
)

func Test(t *testing.T) {
	harness.Validate(
		t,
		func(gs *goldsmith.Goldsmith) {
			gs.FilterPush(New("**/*.txt", "*.md"))
		},
	)
}

func TestCaseSensitivity(t *testing.T) {
	file, err := new(goldsmith.Context).CreateFileFromReader("Dir/File.txt", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		pattern       string
		caseSensitive bool
		want          bool
	}{
		{"dir/*.TXT", false, true},
		{"dir/*.TXT", true, false},
		{"Dir/*.txt", true, true},
	} {
		if got := New(tc.pattern).CaseSensitive(tc.caseSensitive).Accept(file); got != tc.want {
			t.Errorf("pattern %q with case sensitivity %t: Accept() = %t, want %t", tc.pattern, tc.caseSensitive, got, tc.want)
		}
	}
}
