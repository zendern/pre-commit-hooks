// Package runson reads the runner labels and group name a GitHub Actions job's
// runs-on names.
package runson

import (
	"cmp"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// Label is one runner label or group name, after aliases are followed, and the
// node a finding about it is reported at: the outermost alias it was reached
// through, a reused job's key included, else the label itself. An allow marker
// on either counts: one on the anchored label covers every use, one on an
// alias that use only.
type Label struct {
	Node  *yaml.Node
	At    *yaml.Node
	Group bool // a group name, from the {group, labels} form
}

// Of returns a job's runs-on key and value, as written, and its labels. A job
// reused whole (`b: *a`) has its labels reported at its own key, name. A job
// that calls a reusable workflow has no runs-on, so it has no labels.
func Of(name, job *yaml.Node) (key, value *yaml.Node, labels []Label) {
	var at *yaml.Node
	if job.Kind == yaml.AliasNode {
		at = name
	}
	key, value = yamlnode.Entry(job, "runs-on")
	return key, value, Labels(value, at)
}

// Labels flattens a runs-on value, in any of its forms (a label, a list of
// labels, or a {group, labels} mapping), into its group name, if any, and its
// labels. at is the outermost alias already passed through, or nil.
func Labels(runsOn, at *yaml.Node) []Label {
	if runsOn == nil {
		return nil
	}
	switch runsOn.Kind {
	case yaml.AliasNode:
		return Labels(runsOn.Alias, cmp.Or(at, runsOn))
	case yaml.ScalarNode:
		return []Label{{Node: runsOn, At: cmp.Or(at, runsOn)}}
	case yaml.SequenceNode:
		var all []Label
		for _, item := range runsOn.Content {
			all = append(all, Labels(item, at)...)
		}
		return all
	default: // a {group, labels} mapping
		_, g := yamlnode.Entry(runsOn, "group")
		groups := Labels(g, at)
		for i := range groups {
			groups[i].Group = true
		}
		_, l := yamlnode.Entry(runsOn, "labels")
		return append(groups, Labels(l, at)...)
	}
}
