# A model of the parallel-slot protocol

`Slots.tla` is a TLA+ model, written in PlusCal, of how the reporter keeps the number of tests that run at once within the parallel limit.
It covers `Parallel()`, the function that `start()` returns, and `waitParallel()` and `release()` of the test context.

The model checker TLC explores every schedule of the model on three small trees.
The Go tests of the package check the same rules on the reporter itself, on the schedules that a test run takes.

The model is a hand-written copy of `reporter.go` and `context.go` as of commit 7f551a27.
Nothing derives it from the code, so a change to the protocol there needs the same change here.
`trace.sh` checks that the two still agree: it compares recorded runs of the reporter with the model.

## What TLC checks

| In the model | Statement | In the Go tests (`runTree`) |
|---|---|---|
| `SlotInv` | The nodes whose own code runs are at most `running`: each of them holds a count. | The section check: sections in progress <= running count |
| `CountInv` | `0 <= running <= Max` | The section check: running count <= limit |
| `FinalInv` | When every node is done, `running = 1` and `numWaiting = 0`. | The running count and the waiting tests after a run |
| No deadlock | Until every node is done, some node can take a step. | The run ends within its timeout |
| `Termination` | With a fair schedule, every node ends. | Every function is called and reaches its last section |

`check.sh` lists the configurations. TLC checks `Termination` on two of the configurations that have to pass, because it takes much longer than the invariants.

## The trees

| Module | Tree | Initial states |
|---|---|---|
| `MCPlain` | `root -> a, b`; `a -> a1, a2` | 512 |
| `MCRetry` | `root -> p, b`; `p` has a retry policy and one attempt `t`; `t -> c` | 128 |
| `MCDeep` | `root -> p, b`; `p` has a retry policy and one attempt `t`; `t -> c1, c2` | 512 |

An initial state chooses, for each node, whether it calls `Parallel()` and whether it has a teardown or a cleanup.
The root and a node with a retry policy never call `Parallel()`, and a node with a retry policy has no teardown and no cleanup of its own.

`TestParallel_ModelTrees` runs the reporter on the same trees in every one of these initial states, with limits 1, 2, and 3.

## How the labels map to the code

| Labels | Code |
|---|---|
| `Start` | The goroutine of the node starts: `go child.run(f)` of its parent |
| `Par`, `ParSend`, `ParAck`, `ParBar`, `ParWait` | `Parallel()`: `r.done <- true`, `<-r.parent.barrier`, `r.context.waitParallel()`. An attempt hands the call to the node that has the retry policy. |
| `Body` | The function of the node |
| `Kid`, `KidRecv` | `Run`: `go child.run(f)` and `<-child.done` |
| `Fin`, `FinA`, `FBar`, `FWait`, `FTake` | The function that `start()` returns: `release()`, `close(r.barrier)`, the wait for the parallel children, and `waitParallel()` when the node has to hold a count again |
| `PostChk`, `Post`, `PostEnd` | The teardowns and cleanups of the node |
| `MisSend`, `MisAck`, `MisBar`, `MisWait` | `Parallel()` called by a cleanup, with `Misuse = TRUE` only |
| `FEnd`, `FDone`, `FAck` | The last `release()` and `r.done <- true` |
| `WP`, `WPRecv` | `waitParallel()` |
| `RL`, `RLSent` | `release()` |

## What the model leaves out

- The locks of a reporter.
- Retries: a node with a retry policy runs one attempt.
- Failures and panics.
- Teardowns that have children.
- A call of `Parallel()` that is not the first step of a function.
- The unsupported uses of `Parallel()`, except the one that `Misuse = TRUE` adds: a cleanup of a sequential node calls `Parallel()`.

## Run TLC

You need Java and `tla2tools.jar` of the TLA+ tools.
CI uses v1.7.4 with the Java of its runner, and runs both commands on a pull request that changes this directory.

```console
curl -fsSLO https://github.com/tlaplus/tlaplus/releases/download/v1.7.4/tla2tools.jar
reporter/tla/check.sh tla2tools.jar translation
reporter/tla/check.sh tla2tools.jar
```

The first `check.sh` command checks that the translation in `Slots.tla` matches its PlusCal algorithm.
The second one runs TLC on every configuration and compares each result with the expected one.

Some configurations expect an error, at least one for each row of the table in "What TLC checks".
The code before #899 (`Fixed = FALSE`) breaks `SlotInv`, `CountInv`, and `FinalInv`. The unsupported use (`Misuse = TRUE`) ends in a deadlock, and without the check for deadlock it breaks `Termination`.
A check that never fails would check nothing.

TLC v1.7.4 opens a local port when it starts, so it fails where that is not allowed, for example in a sandbox.

## Check runs of the reporter against the model

TLC checks the model, and the Go tests check the reporter.
`trace.sh` checks that the two follow the same protocol: every run that `TestParallel_ModelTrees` takes has to be a behaviour of the model.

```console
mkdir traces
SCENARIGO_TLA_TRACE_DIR="$PWD/traces" go test ./reporter/ -run '^TestParallel_ModelTrees$' -count=1
reporter/tla/trace.sh tla2tools.jar traces
```

The test records two kinds of events: every change of the counters `running` and `numWaiting`, and the start of every section of test code.
Both happen with the mutex of the test context held, so the test records them in the order in which they happen.
With `SCENARIGO_TLA_TRACE_DIR` set, it writes the events of its runs to that directory, as one TLA+ module for each tree and limit.
Name an empty directory by its absolute path: `go test` runs the test in the directory of the package, and `trace.sh` checks every module that it finds.

`trace.sh` runs TLC on each module with `SlotsTrace.tla`.
There, a step of the model that has an event can happen only when it matches the next event of the run, and the other steps can happen at any time.
A run that TLC cannot follow to its end is a difference between the reporter and the model, and one of the two has to change.

Each module also holds one run that the model has to reject: the first run without its last event.
`trace.sh` fails if TLC accepts it.

CI runs these commands on a pull request that changes the `reporter` directory.

The check has these limits:

- It covers the schedules that the runs of the test took, one for each case, not every schedule of the reporter.
- A change of a counter has no node in the events, so TLC accepts a run when some assignment of the changes to the nodes fits the model.
- It covers what the model covers: see "What the model leaves out".
- For the runs that are not behaviours of the model, `trace.sh` prints their number and the names of the first five of each module. It does not say at which event the model stops.

## Change the model

Edit the algorithm in the comment of `Slots.tla`, then translate it again in this directory:

```console
java -cp <path to tla2tools.jar> pcal.trans -nocfg Slots.tla
```

Use v1.7.4 for the translation. Another version can order the declarations differently, and CI compares the file with what v1.7.4 writes.
The translator keeps the previous file as `Slots.old`. Do not commit it.

`SlotsTrace.tla` names the labels `WP`, `RL`, `Body`, `Kid`, and `Post`, and the procedures and the process of the algorithm. A change to one of them needs the same change there.
