package main

import (
	"bytes"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// presetsYAML maps each preset name to its requirements (see presets.yaml). It
// is a variable so a test can swap in a broken file.
//
//go:embed presets.yaml
var presetsYAML []byte

// requirement is one thing a config must have: any one of ids, as asked for by
// source (a preset or --ids).
type requirement struct {
	ids    []string
	preset string // empty for --ids
}

// run checks each pre-commit config in args and returns the exit code: 0 when
// every requirement is met, 1 when one is not or a file can't be read, 2 for a
// bad or missing flag.
func run(args []string, stdout, stderr io.Writer) int {
	var names, ids, skip []string
	flags := flag.NewFlagSet("require-hooks", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.Func("preset", "comma-separated presets whose hooks are required", appendList(&names))
	flags.Func("ids", "comma-separated hook ids that are required", appendList(&ids))
	flags.Func("skip", "comma-separated hook ids whose requirements are dropped", appendList(&skip))
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if len(names) == 0 && len(ids) == 0 {
		_, _ = fmt.Fprintln(stderr, "pass --preset or --ids to say which hooks are required")
		return 2
	}
	presets, err := parsePresets(presetsYAML)
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "presets.yaml: %v\n", err)
		return 1
	}
	reqs, err := requirements(presets, names, ids, skip)
	if err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return 2
	}

	failed := false
	for _, path := range flags.Args() {
		missing, err := checkFile(path, reqs)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		for _, r := range missing {
			_, _ = fmt.Fprintln(stdout, describe(path, r))
			failed = true
		}
	}
	if !failed {
		return 0
	}
	_, _ = fmt.Fprintln(stderr, "Add the missing hooks to the config, or drop a requirement with --skip=<hook id>.")
	return 1
}

// appendList is a flag.Func that adds each comma-separated item of a value to
// dst, so a flag can be given a list, be repeated, or both.
func appendList(dst *[]string) func(string) error {
	return func(v string) error {
		for item := range strings.SplitSeq(v, ",") {
			if item = strings.TrimSpace(item); item != "" {
				*dst = append(*dst, item)
			}
		}
		return nil
	}
}

// describe is the one-line report for a requirement a config doesn't meet.
func describe(path string, r requirement) string {
	source := "(--ids)"
	if r.preset != "" {
		source = "(preset " + r.preset + ")"
	}
	if len(r.ids) == 1 {
		return fmt.Sprintf("%s: missing hook %q %s", path, r.ids[0], source)
	}
	quoted := make([]string, len(r.ids))
	for i, id := range r.ids {
		quoted[i] = fmt.Sprintf("%q", id)
	}
	return fmt.Sprintf("%s: missing one of %s %s", path, strings.Join(quoted, ", "), source)
}

// parsePresets reads presets.yaml: a mapping of preset name to a list whose
// items are a hook id or a list of alternative hook ids.
func parsePresets(data []byte) (map[string][][]string, error) {
	var doc yaml.Node
	if err := yaml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	root := yamlnode.Root(&doc)
	if root == nil || root.Kind != yaml.MappingNode {
		return nil, errors.New("want a mapping of preset names to lists")
	}
	presets := map[string][][]string{}
	for name, list := range yamlnode.Pairs(root) {
		if list.Kind != yaml.SequenceNode {
			return nil, fmt.Errorf("preset %q: want a list", name.Value)
		}
		for _, item := range list.Content {
			alts, err := alternatives(item)
			if err != nil {
				return nil, fmt.Errorf("preset %q: %w", name.Value, err)
			}
			presets[name.Value] = append(presets[name.Value], alts)
		}
	}
	return presets, nil
}

// alternatives reads one preset item: a hook id, or a list of hook ids.
func alternatives(item *yaml.Node) ([]string, error) {
	if item.Kind == yaml.ScalarNode {
		return []string{item.Value}, nil
	}
	if item.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("line %d: want a hook id or a list of hook ids", item.Line)
	}
	ids := make([]string, 0, len(item.Content))
	for _, id := range item.Content {
		if id.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("line %d: want a hook id", id.Line)
		}
		ids = append(ids, id.Value)
	}
	return ids, nil
}

// requirements lists what the flags ask for, in order: each preset's
// requirements, then each --ids hook. A requirement asked for twice (the same
// set of ids) is kept once, where it first appears, and one that names a
// skipped id is dropped.
func requirements(presets map[string][][]string, names, ids, skip []string) ([]requirement, error) {
	var all []requirement
	for _, name := range names {
		list, ok := presets[name]
		if !ok {
			known := slices.Sorted(maps.Keys(presets))
			return nil, fmt.Errorf("unknown preset %q; known presets: %s", name, strings.Join(known, ", "))
		}
		for _, alts := range list {
			all = append(all, requirement{ids: alts, preset: name})
		}
	}
	for _, id := range ids {
		all = append(all, requirement{ids: []string{id}})
	}

	seen := map[string]bool{}
	var reqs []requirement
	for _, r := range all {
		key := strings.Join(slices.Sorted(slices.Values(r.ids)), "\n")
		if seen[key] || slices.ContainsFunc(r.ids, func(id string) bool { return slices.Contains(skip, id) }) {
			continue
		}
		seen[key] = true
		reqs = append(reqs, r)
	}
	return reqs, nil
}

func checkFile(path string, reqs []requirement) ([]requirement, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	have, err := hookIDs(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	var missing []requirement
	for _, r := range reqs {
		if !slices.ContainsFunc(r.ids, func(id string) bool { return have[id] }) {
			missing = append(missing, r)
		}
	}
	return missing, nil
}

// hookIDs returns the id of every hook in a pre-commit config, from every repo
// (remote, local, builtin or meta). Aliases are followed.
func hookIDs(r io.Reader) (map[string]bool, error) {
	ids := map[string]bool{}
	var doc yaml.Node
	if err := yaml.NewDecoder(r).Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return ids, nil
		}
		return nil, err
	}
	_, repos := yamlnode.Entry(yamlnode.Root(&doc), "repos")
	for _, repo := range items(repos) {
		_, hooks := yamlnode.Entry(repo, "hooks")
		for _, hook := range items(hooks) {
			_, id := yamlnode.Entry(hook, "id")
			if id = yamlnode.Resolve(id); id != nil && id.Kind == yaml.ScalarNode {
				ids[id.Value] = true
			}
		}
	}
	return ids, nil
}

// items returns a sequence node's items, following an alias, or nil for any
// other node.
func items(n *yaml.Node) []*yaml.Node {
	n = yamlnode.Resolve(n)
	if n == nil || n.Kind != yaml.SequenceNode {
		return nil
	}
	return n.Content
}
