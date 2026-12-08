package reporter

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// traceDirEnv names the directory in which TestParallel_ModelTrees writes the events of its
// runs: one TLA+ module for each tree and limit. tla/trace.sh checks with TLC that every run
// is a behaviour of the model in tla/Slots.tla. Unset, the test writes nothing.
const traceDirEnv = "SCENARIGO_TLA_TRACE_DIR"

// rejectedSuffix ends the name of a run that the model has to reject. tla/trace.sh tells
// such a run from the others by this suffix.
const rejectedSuffix = " without its last event"

// traceRun is a run of the reporter on a tree.
type traceRun struct {
	name   string
	root   *treeNode
	events []probeEvent
}

func writeTraceModule(t *testing.T, dir, module string, limit int, runs []traceRun) {
	t.Helper()
	text, err := traceModule(module, limit, runs)
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, module+".tla"), []byte(text), 0o600)
	}
	if err != nil {
		t.Fatalf("failed to write the events of the runs: %s", err)
	}
}

// traceModule returns a TLA+ module that extends tla/SlotsTrace.tla with the tree of the
// runs, which has to be the same for all of them, and with what each run chose and did.
//
// It adds one run that the model has to reject: the first run without its last event.
// What a run chose fixes how many steps with an event the model takes to its end, so the
// model cannot follow a trace that is one event short to its end.
// tla/trace.sh fails if TLC accepts that run: a specification that accepts everything would
// check nothing.
func traceModule(module string, limit int, runs []traceRun) (string, error) {
	if len(runs) == 0 {
		return "", errors.New("no run")
	}
	record := func(name string, m *treeModel, trace []string) string {
		// tla/trace.sh reads the names of the runs from the lines that start like the first one.
		return fmt.Sprintf("  [name |-> %q,\n   calls |-> {%s}, posts |-> {%s},\n   trace |-> <<%s>>]",
			name, strings.Join(m.calls, ", "), strings.Join(m.posts, ", "), strings.Join(trace, ", "))
	}
	var b strings.Builder
	var tree, rejected string
	for i, run := range runs {
		m, err := modelOf(run.root)
		if err != nil {
			return "", fmt.Errorf("%s: %w", run.name, err)
		}
		trace, err := m.trace(run.events)
		if err != nil {
			return "", fmt.Errorf("%s: %w", run.name, err)
		}
		if i == 0 {
			if len(trace) == 0 {
				return "", fmt.Errorf("%s: no event", run.name)
			}
			tree = m.tree
			rejected = record(run.name+rejectedSuffix, m, trace[:len(trace)-1])
			fmt.Fprintf(&b, "---- MODULE %s ----\nEXTENDS SlotsTrace\n\n%sTMax == %d\nTRuns == <<\n", module, tree, limit)
		} else if m.tree != tree {
			return "", fmt.Errorf("%s: its tree differs from the tree of %s", run.name, runs[0].name)
		}
		b.WriteString(record(run.name, m, trace))
		b.WriteString(",\n")
	}
	b.WriteString(rejected)
	b.WriteString("\n>>\n====\n")
	return b.String(), nil
}

// treeModel is a tree in the terms of the model.
type treeModel struct {
	// tree defines the constants of tla/Slots.tla for the shape of the tree.
	tree string
	// The nodes that call Parallel, and those that have a teardown or a cleanup.
	calls, posts []string
	// sections maps the start of a section to its event in tla/SlotsTrace.tla.
	// A section that the model has no step for maps to "".
	sections map[probeEvent]string
}

// modelOf returns the model of the tree under root. A node with a retry policy is two nodes
// of the model, as in tla/MCRetry.tla: the node, and its attempt, whose name ends in "#1".
func modelOf(root *treeNode) (*treeModel, error) {
	m := &treeModel{sections: map[probeEvent]string{}}
	var nodes, policy, attempt, parent, kids []string
	q := strconv.Quote
	var walk func(n *treeNode, parentName string) error
	walk = func(n *treeNode, parentName string) error {
		if n.parallel == parallelAfterSection || n.failAttempts > 0 || n.end != endReturn || len(n.teardowns)+len(n.cleanups) > 1 {
			return fmt.Errorf("the model does not cover the node %s", n.name)
		}
		name := n.name
		nodes = append(nodes, q(name))
		parent = append(parent, fmt.Sprintf("(%s :> %s)", q(name), parentName))
		if n.retry {
			// What the function of the node does is what its attempt does.
			name += "#1"
			policy = append(policy, q(n.name))
			attempt = append(attempt, q(name))
			nodes = append(nodes, q(name))
			parent = append(parent, fmt.Sprintf("(%s :> %s)", q(name), q(n.name)))
			kids = append(kids, fmt.Sprintf("(%s :> <<%s>>)", q(n.name), q(name)))
		}
		if n.parallel == parallelFirst {
			m.calls = append(m.calls, q(name))
		}
		m.sections[probeEvent{node: n, part: sectionBefore}] = fmt.Sprintf(`<<"body", %s>>`, q(name))
		m.sections[probeEvent{node: n, part: sectionAfter}] = fmt.Sprintf(`<<"after", %s>>`, q(name))
		post := fmt.Sprintf(`<<"post", %s>>`, q(name))
		for _, td := range n.teardowns {
			if len(td.children)+len(td.teardowns)+len(td.cleanups) > 0 || td.parallel != parallelNever || td.retry || td.end != endReturn {
				return fmt.Errorf("the model does not cover the teardown %s", td.name)
			}
			m.posts = append(m.posts, q(name))
			m.sections[probeEvent{node: td, part: sectionBefore}] = post
			m.sections[probeEvent{node: td, part: sectionAfter}] = ""
		}
		for _, end := range n.cleanups {
			if end != endReturn {
				return fmt.Errorf("the model does not cover the cleanup of %s", n.name)
			}
			m.posts = append(m.posts, q(name))
			m.sections[probeEvent{node: n, part: sectionCleanup}] = post
		}
		children := make([]string, len(n.children))
		for i, c := range n.children {
			children[i] = q(c.name)
			if err := walk(c, q(name)); err != nil {
				return err
			}
		}
		kids = append(kids, fmt.Sprintf("(%s :> <<%s>>)", q(name), strings.Join(children, ", ")))
		return nil
	}
	if err := walk(root, "None"); err != nil {
		return nil, err
	}
	set := func(s []string) string { return "{" + strings.Join(s, ", ") + "}" }
	m.tree = fmt.Sprintf("TNodes == %s\nTParent == %s\nTKids == %s\nTPolicy == %s\nTAttempt == %s\n",
		set(nodes), strings.Join(parent, " @@ "), strings.Join(kids, " @@ "), set(policy), set(attempt))
	return m, nil
}

// trace returns the events of a run as tla/SlotsTrace.tla names them.
func (m *treeModel) trace(events []probeEvent) ([]string, error) {
	trace := make([]string, 0, len(events))
	for _, e := range events {
		if e.slot != "" {
			trace = append(trace, fmt.Sprintf(`<<%q, "">>`, string(e.slot)))
			continue
		}
		event, ok := m.sections[e]
		if !ok {
			return nil, fmt.Errorf("the section %q of %s is not a section of the tree", e.part, e.node.name)
		}
		if event != "" {
			trace = append(trace, event)
		}
	}
	return trace, nil
}
