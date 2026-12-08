package reporter

import (
	"fmt"
	"os"
	"testing"
)

// modelTree is a tree that TLC checks the model in tla/Slots.tla on. build returns its nodes,
// the root first. A node with a retry policy stands for two nodes of the model: the node
// that has the policy and its attempt.
type modelTree struct {
	name  string
	build func() []*treeNode
}

var modelTrees = []modelTree{
	{
		name: "MCPlain",
		build: func() []*treeNode {
			a1, a2, b := &treeNode{name: "a1"}, &treeNode{name: "a2"}, &treeNode{name: "b"}
			a := &treeNode{name: "a", children: []*treeNode{a1, a2}}
			root := &treeNode{name: "root", children: []*treeNode{a, b}}
			return []*treeNode{root, a, b, a1, a2}
		},
	},
	{
		name: "MCRetry",
		build: func() []*treeNode {
			c, b := &treeNode{name: "c"}, &treeNode{name: "b"}
			p := &treeNode{name: "p", retry: true, children: []*treeNode{c}}
			root := &treeNode{name: "root", children: []*treeNode{p, b}}
			return []*treeNode{root, p, c, b}
		},
	},
	{
		name: "MCDeep",
		build: func() []*treeNode {
			c1, c2, b := &treeNode{name: "c1"}, &treeNode{name: "c2"}, &treeNode{name: "b"}
			p := &treeNode{name: "p", retry: true, children: []*treeNode{c1, c2}}
			root := &treeNode{name: "root", children: []*treeNode{p, b}}
			return []*treeNode{root, p, c1, c2, b}
		},
	},
}

// TestParallel_ModelTrees runs the reporter on what TLC checks the model on: the trees of
// tla/MC*.tla, in every initial state of the model. An initial state chooses, for each node
// but the root, whether it calls Parallel, and for each node whether it has a teardown or a
// cleanup. TLC explores every schedule of the model. This test takes one schedule of the
// reporter for each state, once with teardowns and once with cleanups.
//
// With traceDirEnv set, it also writes the events of the runs there. tla/trace.sh then checks
// with TLC that the schedule that each run took is one of the schedules of the model.
func TestParallel_ModelTrees(t *testing.T) {
	traceDir := os.Getenv(traceDirEnv)
	for _, tree := range modelTrees {
		t.Run(tree.name, func(t *testing.T) {
			n := len(tree.build())
			for _, limit := range []int{1, 2, 3} {
				t.Run(fmt.Sprintf("limit=%d", limit), func(t *testing.T) {
					var runs []traceRun
					for parallel := range 1 << (n - 1) {
						for post := range 1 << n {
							for _, kind := range []string{"teardown", "cleanup"} {
								nodes := tree.build()
								for i, node := range nodes {
									if i > 0 && parallel&(1<<(i-1)) != 0 {
										node.parallel = parallelFirst
									}
									if post&(1<<i) == 0 {
										continue
									}
									if kind == "teardown" {
										node.teardowns = []*treeNode{{name: node.name + "-teardown"}}
									} else {
										node.cleanups = []endKind{endReturn}
									}
								}
								name := fmt.Sprintf("parallel=%0*b,post=%0*b,%s", n-1, parallel, n, post, kind)
								events, ended := runTree(t, name, limit, nodes[0])
								if !ended {
									t.Fatalf("stopped at %s because its run did not end", name)
								}
								if events != nil {
									runs = append(runs, traceRun{name: t.Name() + "/" + name, root: nodes[0], events: events})
								}
							}
						}
					}
					if traceDir != "" && len(runs) > 0 {
						writeTraceModule(t, traceDir, fmt.Sprintf("Trace_%s_limit%d", tree.name, limit), limit, runs)
					}
				})
			}
		})
	}
}
