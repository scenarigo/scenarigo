----------------------------- MODULE SlotsTrace -----------------------------
(*
Checks that runs of the reporter are behaviours of the model in Slots.tla.

TestParallel_ModelTrees records what the reporter does. For each tree and
parallel limit it writes one module that extends this one and defines the tree
and its runs. A run has a trace: the steps that the reporter took with the
mutex of the test context held, so their order in the trace is the order in
which they happened:

  <<"acquire", "">>   waitParallel took a count                  (label WP)
  <<"queue", "">>     waitParallel waits for a count             (label WP)
  <<"release", "">>   release gave a count back                  (label RL)
  <<"handover", "">>  release gave its count to a waiting test   (label RL)
  <<"body", n>>       the function of n starts its own code      (label Body)
  <<"after", n>>      it goes on after its last child            (label Kid)
  <<"post", n>>       the teardown or the cleanup of n starts    (label Post)

The reporter does not say which node a change of the counters belongs to.
The other steps of the model are not in a trace: TLC looks for a way to take
them between the recorded ones.

A run is a behaviour of the model if TLC reaches a state in which every event
of its trace is matched and every node is done. TLC prints the name of the run
there, and trace.sh compares the printed names with the runs of the module.
*)
EXTENDS Slots

\* The runs, a sequence of records:
\*   name   the name of the Go subtest
\*   calls  the nodes that call Parallel()
\*   posts  the nodes that have a teardown or a cleanup
\*   trace  the recorded events
CONSTANT Runs

VARIABLES run,  \* the run that this behaviour follows
          idx   \* the next event of its trace to match

\* The specification reads the runs through this definition. TLC works out the
\* value of a definition without parameters once. It works out a constant that
\* the configuration replaces with an expression at every use, and the runs
\* are a large expression: 1,024 of them took 203 s to check that way, and 6 s
\* this way.
TheRuns == Runs

Trace == TheRuns[run].trace

Match(kind, n) == /\ idx <= Len(Trace)
                  /\ Trace[idx] = <<kind, n>>
                  /\ idx' = idx + 1

\* The labels of the steps that are in a trace.
Recorded == {"WP", "RL", "Body", "Kid", "Post"}

\* What the run chose comes before Init. TLC then checks the choice against
\* Init and does not go through every initial state of the model for every run.
TraceInit == /\ run \in 1..Len(TheRuns)
             /\ callsParallel = [n \in Nodes |-> n \in TheRuns[run].calls]
             /\ hasPost = [n \in Nodes |-> n \in TheRuns[run].posts]
             /\ Init
             /\ idx = 1

Step == \E self \in Nodes :
  \/ WP(self) /\ Match(IF running < Max THEN "acquire" ELSE "queue", "")
  \/ RL(self) /\ Match(IF numWaiting = 0 THEN "release" ELSE "handover", "")
  \* A node with a retry policy has no code of its own.
  \/ Body(self) /\ IF self \in Policy THEN UNCHANGED idx ELSE Match("body", self)
  \/ Kid(self) /\ IF self \notin Policy /\ i[self] > Len(Kids[self])
                    THEN Match("after", self)
                    ELSE UNCHANGED idx
  \/ Post(self) /\ Match("post", self)
  \/ /\ pc[self] \notin Recorded
     /\ WaitParallel(self) \/ Release(self) \/ node(self)
     /\ UNCHANGED idx

\* The model accepts the run. The step changes nothing: it is here for what it
\* prints.
Accept == /\ idx = Len(Trace) + 1
          /\ AllDone
          /\ PrintT("accepted " \o TheRuns[run].name)
          /\ UNCHANGED <<vars, idx>>

TraceNext == (Step \/ Accept) /\ UNCHANGED run

TraceSpec == TraceInit /\ [][TraceNext]_<<vars, idx, run>>
=============================================================================
