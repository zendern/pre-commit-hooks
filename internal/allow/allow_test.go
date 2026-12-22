package allow

import (
	"slices"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// scalars parses src, a mapping of names to values, and returns each value node
// by name.
func scalars(t *testing.T, src string) map[string]*yaml.Node {
	t.Helper()
	root, err := yamlnode.Parse(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	nodes := map[string]*yaml.Node{}
	for k, v := range yamlnode.Pairs(root) {
		nodes[k.Value] = v
	}
	return nodes
}

// lines returns the lines of nodes.
func lines(nodes []*yaml.Node) []int {
	var ls []int
	for _, n := range nodes {
		ls = append(ls, n.Line)
	}
	return ls
}

func TestOn(t *testing.T) {
	n := scalars(t, "a: x # h: allow\nb: x # h: allow, it has to\nc: x # other: allow\nd: x # h:allow\ne: x\n")
	m := New("h")

	for name, want := range map[string]bool{"a": true, "b": true, "c": false, "d": false, "e": false} {
		if got := m.On(n[name]); got != want {
			t.Errorf("On(%s) = %v, want %v", name, got, want)
		}
	}
	if m.On(nil) {
		t.Error("On(nil) = true, want false")
	}
}

func TestExempt(t *testing.T) {
	n := scalars(t, "a: x # h: allow\nb: x\n")
	m := New("h")

	if !m.Exempt(nil, n["b"], n["a"]) {
		t.Error("Exempt with a marked node = false, want true")
	}
	if m.Exempt(n["b"], nil) {
		t.Error("Exempt with no marked node = true, want false")
	}
	if m.Exempt() {
		t.Error("Exempt() = true, want false")
	}
}

func TestUnused(t *testing.T) {
	n := scalars(t, "a: x # h: allow\nb: x # h: allow\nc: x # h: allow\nd: x # h: allow\ne: x\nf: x # h: allow\n")
	m := New("h")

	m.Note(n["d"], n["c"], n["e"], n["b"])
	m.Exempt(n["b"])
	m.Note(n["b"]) // noting again doesn't undo the use
	m.Exempt(n["e"])
	m.Note(n["a"])
	m.Note(n["a"])
	// f is never looked at, so it is not reported.

	if got, want := lines(m.Unused()), []int{1, 3, 4}; !slices.Equal(got, want) {
		t.Errorf("Unused lines %v, want %v", got, want)
	}
}

func TestUnusedSameLineByColumn(t *testing.T) {
	root, err := yamlnode.Parse(strings.NewReader("a: [x, y] # h: allow\n"))
	if err != nil {
		t.Fatal(err)
	}
	_, list := yamlnode.Entry(root, "a")
	x, y := list.Content[0], list.Content[1]
	// Two nodes on one line: give both the marker, as a hook can see it on
	// either.
	x.LineComment, y.LineComment = list.LineComment, list.LineComment
	m := New("h")

	m.Note(y, x)

	if got := m.Unused(); len(got) != 2 || got[0] != x || got[1] != y {
		t.Errorf("Unused = %v, want x then y", got)
	}
}

func TestUnusedNone(t *testing.T) {
	if got := New("h").Unused(); got != nil {
		t.Errorf("Unused = %v, want nil", got)
	}
}

func TestMessage(t *testing.T) {
	if got, want := Message("no-latest-runners"), `"# no-latest-runners: allow" is not needed`; got != want {
		t.Errorf("Message = %q, want %q", got, want)
	}
}
