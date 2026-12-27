package operator

import (
	"strings"
	"testing"

	"go.foosoft.net/goldsmith"
	"go.foosoft.net/goldsmith/filters/condition"
)

type pathIs string

func (pathIs) Name() string { return "path-is" }

func (p pathIs) Accept(file *goldsmith.File) bool { return file.Path() == string(p) }

func TestOperators(t *testing.T) {
	file, err := new(goldsmith.Context).CreateFileFromReader("a.txt", strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	yes, no := condition.New(true), condition.New(false)

	for _, tc := range []struct {
		name   string
		filter goldsmith.Filter
		want   bool
	}{
		{"empty And", And(), true},
		{"empty Or", Or(), false},
		{"And all true", And(yes, yes), true},
		{"And with false first", And(no, yes), false},
		{"And with false last", And(yes, no), false},
		{"Or all false", Or(no, no), false},
		{"Or with true first", Or(yes, no), true},
		{"Or with true last", Or(no, yes), true},
		{"Not true", Not(yes), false},
		{"Not false", Not(no), true},
		{"nested", And(Or(no, yes), Not(And(yes, no))), true},
		{"file match", And(yes, pathIs("a.txt")), true},
		{"file mismatch", Or(no, pathIs("b.txt")), false},
		{"negated file mismatch", Not(pathIs("b.txt")), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.filter.Accept(file); got != tc.want {
				t.Fatalf("Accept() = %t, want %t", got, tc.want)
			}
		})
	}
}
