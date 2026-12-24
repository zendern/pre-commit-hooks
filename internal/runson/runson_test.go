package runson

import (
	"fmt"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// labelsOf returns each job's labels as "job: value@line" items, with a
// leading + on a group name, where line is the node it is reported at.
func labelsOf(t *testing.T, src string) []string {
	t.Helper()
	root, err := yamlnode.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	_, jobs := yamlnode.Entry(root, "jobs")
	var got []string
	for name, job := range yamlnode.Pairs(jobs) {
		_, _, labels := Of(name, job)
		for _, l := range labels {
			g := ""
			if l.Group {
				g = "+"
			}
			got = append(got, fmt.Sprintf("%s: %s%s@%d", name.Value, g, l.Node.Value, l.At.Line))
		}
	}
	return got
}

func TestOf(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want []string
	}{
		{"scalar", "jobs:\n  a:\n    runs-on: x\n", []string{"a: x@3"}},
		{"flow list", "jobs:\n  a:\n    runs-on: [x, y]\n", []string{"a: x@3", "a: y@3"}},
		{"block list", "jobs:\n  a:\n    runs-on:\n      - x\n      - y\n", []string{"a: x@4", "a: y@5"}},
		{
			"group and labels", "jobs:\n  a:\n    runs-on:\n      group: g\n      labels: [x, y]\n",
			[]string{"a: +g@4", "a: x@5", "a: y@5"},
		},
		{"labels only", "jobs:\n  a:\n    runs-on:\n      labels: x\n", []string{"a: x@4"}},
		{"group only", "jobs:\n  a:\n    runs-on:\n      group: g\n", []string{"a: +g@4"}},
		{"no runs-on", "jobs:\n  a:\n    uses: ./.github/workflows/w.yml\n", nil},
		{
			"aliases are reported where used",
			"x: &x lx\nl: &l [ly, lz]\nm: &m {group: mg, labels: ml}\njobs:\n  a:\n    runs-on: *x\n  b:\n    runs-on: *l\n  c:\n    runs-on: [*x, w]\n  d:\n    runs-on: *m\n",
			[]string{"a: lx@6", "b: ly@8", "b: lz@8", "c: lx@10", "c: w@10", "d: +mg@12", "d: ml@12"},
		},
		{
			"a reused job is reported at its key",
			"y: &y yy\njobs:\n  a: &a\n    runs-on: [x, *y]\n  b: *a\n",
			[]string{"a: x@4", "a: yy@4", "b: x@5", "b: yy@5"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := labelsOf(t, tt.src); strings.Join(got, "|") != strings.Join(tt.want, "|") {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOfReturnsTheKeyAndValueAsWritten(t *testing.T) {
	root, err := yamlnode.Parse(strings.NewReader("x: &x lx\njobs:\n  a:\n    runs-on: *x\n"))
	if err != nil {
		t.Fatal(err)
	}
	_, jobs := yamlnode.Entry(root, "jobs")
	name, job := jobs.Content[0], jobs.Content[1]

	key, value, _ := Of(name, job)

	if key == nil || key.Value != "runs-on" || value == nil || value.Kind != yaml.AliasNode {
		t.Errorf("got key %v, value %v; want the runs-on key and the alias", key, value)
	}
}

func TestLabelsNil(t *testing.T) {
	if got := Labels(nil, nil); got != nil {
		t.Errorf("Labels(nil) = %v, want nil", got)
	}
}
