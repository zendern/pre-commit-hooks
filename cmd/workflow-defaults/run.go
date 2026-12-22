package main

import (
	"bytes"
	"cmp"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/zendern/pre-commit-hooks/internal/allow"
	"github.com/zendern/pre-commit-hooks/internal/yamlnode"
)

// hook is this hook's name, which its allow marker starts with.
const hook = "workflow-defaults"

// defaultTypes are the activity types GitHub runs a pull_request or
// pull_request_target trigger on when it lists no types.
var defaultTypes = []string{"opened", "synchronize", "reopened"}

// policy is the checks the flags select.
type policy struct {
	emptyPermissions bool
	concurrency      bool
	prTypes          []string
}

// finding is one missing default, or with warn set one the hook can't check,
// which doesn't fail the hook. With unused set it is an allow marker that
// exempts nothing.
type finding struct {
	line   int
	text   string
	warn   bool
	unused bool
	// exempt are the nodes whose allow marker drops the finding, as well as
	// one on the on: line, which covers the whole file.
	exempt []*yaml.Node
}

// run checks each workflow file in args and returns the exit code: 0 when every
// pull request workflow sets the selected defaults, 1 when one does not, a file
// can't be read or an allow marker exempts nothing, 2 for a bad flag or when no
// check is selected.
func run(args []string, stdout, stderr io.Writer) int {
	var p policy
	flags := flag.NewFlagSet("workflow-defaults", flag.ContinueOnError)
	flags.SetOutput(stderr)
	flags.BoolVar(&p.emptyPermissions, "empty-permissions", false, "require top-level permissions: {}")
	flags.BoolVar(&p.concurrency, "concurrency", false, "require top-level concurrency with cancel-in-progress: true")
	flags.Func("pr-types", "comma-separated pull_request activity types the workflow must run on", func(v string) error {
		for t := range strings.SplitSeq(v, ",") {
			if t = strings.TrimSpace(t); t != "" && !slices.Contains(p.prTypes, t) {
				p.prTypes = append(p.prTypes, t)
			}
		}
		if len(p.prTypes) == 0 {
			return errors.New("list at least one type")
		}
		return nil
	})
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if !p.emptyPermissions && !p.concurrency && len(p.prTypes) == 0 {
		_, _ = fmt.Fprintln(stderr, "select at least one check: --empty-permissions, --concurrency or --pr-types=type,...")
		return 2
	}

	failed, unneeded := false, false
	for _, path := range flags.Args() {
		findings, err := checkFile(path, p)
		if err != nil {
			_, _ = fmt.Fprintf(stderr, "%s: %v\n", path, err)
			failed = true
			continue
		}
		for _, f := range findings {
			if f.unused {
				_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", path, f.line, f.text)
				unneeded = true
				continue
			}
			if f.warn {
				_, _ = fmt.Fprintf(stdout, "%s:%d: warning: %s\n", path, f.line, f.text)
				continue
			}
			_, _ = fmt.Fprintf(stdout, "%s:%d: %s\n", path, f.line, f.text)
			failed = true
		}
	}
	if failed {
		if p.emptyPermissions {
			_, _ = fmt.Fprintln(stderr, "Set top-level permissions: {} so each job grants its token only the scopes it needs.")
		}
		if p.concurrency {
			_, _ = fmt.Fprintln(stderr, "Set top-level concurrency with cancel-in-progress: true so a new push cancels the pull request's run that is still going.")
		}
		if len(p.prTypes) > 0 {
			_, _ = fmt.Fprintln(stderr, "List every activity type the workflow needs under the trigger's types; without types, GitHub runs it only on opened, synchronize and reopened.")
		}
	}
	if unneeded {
		_, _ = fmt.Fprintln(stderr, allow.Hint)
	}
	if failed || unneeded {
		return 1
	}
	return 0
}

func checkFile(path string, p policy) ([]finding, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return check(bytes.NewReader(data), p)
}

// check returns every selected default that one workflow file is missing. Only
// workflows triggered by pull requests are checked.
func check(r io.Reader, p policy) ([]finding, error) {
	root, err := yamlnode.Parse(r)
	if err != nil {
		return nil, err
	}

	// Markers are noted wherever the hook honours one, whichever checks are
	// selected: a marker for a check that doesn't run exempts nothing either.
	m := allow.New(hook)
	onKey, on := yamlnode.Entry(root, "on")
	onFile := []*yaml.Node{onKey, on}
	m.Note(onFile...)
	permissionsKey, permissions := yamlnode.Entry(root, "permissions")
	m.Note(permissionsKey, permissions)
	concurrencyKey, concurrency := yamlnode.Entry(root, "concurrency")
	m.Note(concurrencyKey, concurrency)
	triggers := prTriggers(on)
	for _, t := range triggers {
		m.Note(t.at, t.settings)
	}

	var all []finding
	if len(triggers) > 0 && p.emptyPermissions {
		all = append(all, checkPermissions(permissionsKey, permissions)...)
	}
	if len(triggers) > 0 && p.concurrency {
		all = append(all, checkConcurrency(concurrencyKey, concurrency)...)
	}
	for _, t := range triggers {
		all = append(all, checkTypes(t, p.prTypes)...)
	}
	var findings []finding
	for _, f := range all {
		if !m.Exempt(slices.Concat(onFile, f.exempt)...) {
			findings = append(findings, f)
		}
	}
	for _, n := range m.Unused() {
		findings = append(findings, finding{line: n.Line, text: allow.Message(hook), unused: true})
	}
	return findings, nil
}

// checkPermissions reports top-level permissions that are missing or anything
// but an empty mapping.
func checkPermissions(key, v *yaml.Node) []finding {
	if r := yamlnode.Resolve(v); r != nil && r.Kind == yaml.MappingNode && len(r.Content) == 0 {
		return nil
	}
	l := 1
	if key != nil {
		l = key.Line
	}
	return []finding{{line: l, text: "top-level permissions is not {}", exempt: []*yaml.Node{key, v}}}
}

// checkConcurrency reports top-level concurrency that is missing or doesn't
// set cancel-in-progress: true.
func checkConcurrency(key, v *yaml.Node) []finding {
	if key == nil {
		return []finding{{line: 1, text: "no top-level concurrency"}}
	}
	exempt := []*yaml.Node{key, v}
	var at *yaml.Node
	if v.Kind == yaml.AliasNode {
		at = v
	}
	_, cancel := yamlnode.Entry(v, "cancel-in-progress")
	c := yamlnode.Resolve(cancel)
	if c != nil && strings.Contains(c.Value, "${{") {
		return []finding{{line: cmp.Or(at, cancel).Line, warn: true, exempt: exempt, text: fmt.Sprintf(
			"top-level concurrency cancel-in-progress %q is an expression this hook can't check", c.Value)}}
	}
	if c != nil && c.Tag == "!!bool" && strings.EqualFold(c.Value, "true") {
		return nil
	}
	return []finding{{line: key.Line, text: "top-level concurrency does not set cancel-in-progress: true", exempt: exempt}}
}

// checkTypes reports the wanted activity types a pull request trigger doesn't
// run on.
func checkTypes(t trigger, want []string) []finding {
	have, at := defaultTypes, t.at
	typesKey, types := yamlnode.Entry(t.settings, "types")
	if typesKey != nil {
		have = values(types)
		// Settings reused through an alias are reported at the trigger.
		if t.settings.Kind != yaml.AliasNode {
			at = typesKey
		}
	}
	var missing []string
	for _, w := range want {
		if !slices.Contains(have, w) {
			missing = append(missing, w)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	exempt := []*yaml.Node{t.at, t.settings}
	if typesKey == nil {
		return []finding{{line: at.Line, exempt: exempt, text: fmt.Sprintf("%s has no types, so GitHub's default (%s) does not include %s",
			t.event, strings.Join(defaultTypes, ", "), strings.Join(missing, ", "))}}
	}
	return []finding{{line: at.Line, exempt: exempt, text: fmt.Sprintf("%s types do not include %s", t.event, strings.Join(missing, ", "))}}
}

// trigger is one pull_request or pull_request_target event a workflow runs on.
type trigger struct {
	event string
	// at is where the event is named, and findings about it are reported: its
	// key, list item or the on: value, or the outermost alias passed through.
	at *yaml.Node
	// settings is the event's value in the mapping form of on:, else nil.
	settings *yaml.Node
}

// prTriggers returns the pull request events in a workflow's on: value, in any
// of its forms: an event, a list of events, or a mapping of events to their
// settings.
func prTriggers(on *yaml.Node) []trigger {
	var at *yaml.Node
	if on != nil && on.Kind == yaml.AliasNode {
		at = on
	}
	on = yamlnode.Resolve(on)
	if on == nil {
		return nil
	}
	var all []trigger
	switch on.Kind {
	case yaml.ScalarNode:
		all = []trigger{{event: on.Value, at: cmp.Or(at, on)}}
	case yaml.SequenceNode:
		for _, item := range on.Content {
			all = append(all, trigger{event: yamlnode.Resolve(item).Value, at: cmp.Or(at, item)})
		}
	default: // a mapping of events to their settings
		for k, v := range yamlnode.Pairs(on) {
			all = append(all, trigger{event: k.Value, at: cmp.Or(at, k), settings: v})
		}
	}
	return slices.DeleteFunc(all, func(t trigger) bool {
		return t.event != "pull_request" && t.event != "pull_request_target"
	})
}

// values flattens a types value, one type or a list of them, aliases followed.
// n is never nil: it is the value of a types key, or an item of one.
func values(n *yaml.Node) []string {
	n = yamlnode.Resolve(n)
	if n.Kind != yaml.SequenceNode {
		return []string{n.Value}
	}
	var all []string
	for _, item := range n.Content {
		all = append(all, values(item)...)
	}
	return all
}
