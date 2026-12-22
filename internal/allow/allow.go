// Package allow tracks a hook's allow markers, the `# <hook>: allow` comments
// that exempt a line from it. A hook evaluates every line as if it had no
// marker, uses a marker only to drop a finding, and reports each marker that
// dropped nothing: once the rules change, a marker left behind would otherwise
// hide whatever goes wrong on that line next.
package allow

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Hint is the advice a hook prints after reporting markers that aren't needed.
const Hint = "Remove each allow marker that is not needed: the line passes without it, and a marker left in place would hide a later problem there."

// Message is the report for a marker of hook that exempts nothing.
func Message(hook string) string {
	return fmt.Sprintf("%q is not needed", "# "+hook+": allow")
}

// Markers are one hook's allow markers in one file: each node whose line
// comment carries the marker and that the hook looked at, and whether it
// exempted a finding.
type Markers struct {
	text string
	used map[*yaml.Node]bool
}

// New returns an empty set for hook's marker, `<hook>: allow`.
func New(hook string) *Markers {
	return &Markers{text: hook + ": allow", used: map[*yaml.Node]bool{}}
}

// On reports whether n's line comment carries the marker.
func (m *Markers) On(n *yaml.Node) bool {
	return n != nil && strings.Contains(n.LineComment, m.text)
}

// Note records the markers on nodes, places the hook honours one, without
// using them. Call it for every such place, so a marker there that exempts
// nothing is reported.
func (m *Markers) Note(nodes ...*yaml.Node) {
	m.mark(false, nodes)
}

// Exempt reports whether any of nodes carries the marker, and records those
// markers as used. Call it only for a finding the hook would report.
func (m *Markers) Exempt(nodes ...*yaml.Node) bool {
	return m.mark(true, nodes)
}

// mark records the markers on nodes, as used when use is set, and reports
// whether any node carries one.
func (m *Markers) mark(use bool, nodes []*yaml.Node) bool {
	found := false
	for _, n := range nodes {
		if !m.On(n) {
			continue
		}
		m.used[n] = m.used[n] || use
		found = true
	}
	return found
}

// Unused returns the recorded markers that exempted nothing, in file order.
func (m *Markers) Unused() []*yaml.Node {
	var nodes []*yaml.Node
	for n, used := range m.used {
		if !used {
			nodes = append(nodes, n)
		}
	}
	slices.SortFunc(nodes, func(a, b *yaml.Node) int {
		return cmp.Or(cmp.Compare(a.Line, b.Line), cmp.Compare(a.Column, b.Column))
	})
	return nodes
}
