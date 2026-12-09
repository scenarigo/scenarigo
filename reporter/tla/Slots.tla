------------------------------- MODULE Slots -------------------------------
(*
The parallel-slot protocol of the reporter package: Parallel(), the function
that ends a node (the one that start() returns), and waitParallel() and
release() of the test context.

This is a hand-written copy of reporter.go and context.go as of commit
7f551a27. Nothing derives it from the code: a change to the protocol there
needs the same change here. README.md maps the labels to the code.

A node is a process. Its own code is a section: "Body" (its function) and
"Post" (its teardowns and cleanups). The tree is a constant; which nodes call
Parallel() and which have a teardown or a cleanup is chosen freely in the
initial state, so one run of TLC checks every combination.

Fixed = TRUE is the code after scenarigo#899, FALSE the code before it.

Not in the model: the locks of a reporter, retries after a failed attempt (a
node with a retry policy runs one attempt), failures and panics, teardowns
with children, a call of Parallel() that is not the first step of a function,
and the unsupported uses of Parallel() other than the one that Misuse = TRUE
adds.
*)
EXTENDS Integers, Sequences, FiniteSets, TLC

CONSTANTS Nodes,    \* the nodes of the tree
          Root,     \* the root node
          None,     \* the parent of the root
          Parent,   \* [Nodes -> Nodes \cup {None}]
          Kids,     \* [Nodes -> Seq(Nodes)], the children in the order they are run
          Policy,   \* the nodes that have a retry policy; each has one child, its attempt
          Attempt,  \* the retry attempts
          Max,      \* the parallel limit
          Fixed,    \* TRUE: the code after #899; FALSE: the code before it
          NoPost,   \* TRUE: no node has a teardown or a cleanup
          Misuse    \* TRUE: a cleanup of a sequential node calls Parallel(), an unsupported use

Range(s) == {s[j] : j \in 1..Len(s)}

\* An attempt hands Parallel to its parent, so the protocol runs on the parent's channels.
Owner(n) == IF n \in Attempt THEN Parent[n] ELSE n

(* --fair algorithm Slots {
variables
  callsParallel \in {f \in [Nodes -> BOOLEAN] : ~f[Root] /\ \A n \in Policy : ~f[n]},
  hasPost \in {f \in [Nodes -> BOOLEAN] :
                 (\A n \in Policy : ~f[n]) /\ (NoPost => \A n \in Nodes : ~f[n])},
  running = 1,                          \* testContext.running; the root starts with one count
  numWaiting = 0,                       \* testContext.numWaiting
  sending = [n \in Nodes |-> FALSE],    \* a process blocked in "startParallel <- true"
  started = [n \in Nodes |-> n = Root], \* the parent has started the node's goroutine
  isParallel = [n \in Nodes |-> FALSE],
  barrier = [n \in Nodes |-> FALSE],    \* the node's barrier channel is closed
  chan = [n \in Nodes |-> 0];           \* the node's done channel: 1 while a send waits

define {
  \* The nodes whose own code runs: the function ("Kid" is its code between two children),
  \* a teardown or a cleanup. A node with a retry policy has no code of its own.
  InSection == {n \in Nodes \ Policy : pc[n] \in {"Body", "Kid", "Post", "PostEnd"}}
  AllDone == \A n \in Nodes : pc[n] = "Done"
  \* The count never leaves its range.
  CountInv == running >= 0 /\ running <= Max
  \* Every piece of node code that runs is covered by a count, so at most Max run at once.
  SlotInv == Cardinality(InSection) <= running
  \* A run gives back every count it took.
  FinalInv == AllDone => (running = 1 /\ numWaiting = 0)
}

procedure WaitParallel() {
WP:
  if (running < Max) {
    running := running + 1;
    return;
  } else {
    numWaiting := numWaiting + 1;
  };
WPRecv:
  with (s \in {p \in Nodes : sending[p]}) {
    sending[s] := FALSE;
  };
  return;
}

procedure Release() {
RL:
  if (numWaiting = 0) {
    running := running - 1;
    return;
  } else {
    numWaiting := numWaiting - 1;
    sending[self] := TRUE;
  };
RLSent:
  await ~sending[self];
  return;
}

fair process (node \in Nodes)
variables i = 1, pending = {}, owns = FALSE, holds = TRUE;
{
Start:
  await started[self];
Par:
  if (callsParallel[self]) {
    if (self \in Attempt) {
      isParallel := [isParallel EXCEPT ![self] = TRUE, ![Parent[self]] = TRUE];
    } else {
      isParallel[self] := TRUE;
    };
ParSend:
    chan[Owner(self)] := 1;
ParAck:
    await chan[Owner(self)] = 0;
ParBar:
    await barrier[Parent[Owner(self)]];
ParWait:
    call WaitParallel();
  };
Body:
  skip;
Kid:
  while (i <= Len(Kids[self])) {
    started[Kids[self][i]] := TRUE;
KidRecv:
    await chan[Kids[self][i]] = 1;
    chan[Kids[self][i]] := 0;
    i := i + 1;
  };
Fin:
  \* A node with a retry policy does not wait for its attempts here: they never run in parallel.
  pending := IF self \in Policy THEN {} ELSE {c \in Range(Kids[self]) : isParallel[c]};
  owns := isParallel[self] /\ self \notin Attempt;
FinA:
  if (pending # {}) {
    call Release();
FBar:
    barrier[self] := TRUE;
FWait:
    while (pending # {}) {
      with (c \in {k \in pending : chan[k] = 1}) {
        chan[c] := 0;
        pending := pending \ {c};
      };
    };
FTake:
    if ((Fixed /\ (~owns \/ hasPost[self])) \/ (~Fixed /\ ~isParallel[self])) {
      call WaitParallel();
    } else {
      holds := FALSE;
    };
  } else {
    \* Before #899, a parallel node gave its count back here, before its teardowns and cleanups.
    if (~Fixed /\ owns) {
      holds := FALSE;
      call Release();
    };
  };
PostChk:
  if (hasPost[self]) {
Post:
    \* The unsupported use: the node becomes parallel after "owns" was decided.
    if (Misuse /\ ~isParallel[self] /\ self # Root /\ self \notin Attempt) {
      isParallel[self] := TRUE;
MisSend:
      chan[self] := 1;
MisAck:
      await chan[self] = 0;
MisBar:
      await barrier[Parent[self]];
MisWait:
      call WaitParallel();
    };
PostEnd:
    skip;
  };
FEnd:
  if (Fixed /\ owns /\ holds) {
    call Release();
  };
FDone:
  if (self # Root) {
    chan[self] := 1;
FAck:
    await chan[self] = 0;
  };
}
} *)
\* BEGIN TRANSLATION
VARIABLES callsParallel, hasPost, running, numWaiting, sending, started, 
          isParallel, barrier, chan, pc, stack

(* define statement *)
InSection == {n \in Nodes \ Policy : pc[n] \in {"Body", "Kid", "Post", "PostEnd"}}
AllDone == \A n \in Nodes : pc[n] = "Done"

CountInv == running >= 0 /\ running <= Max

SlotInv == Cardinality(InSection) <= running

FinalInv == AllDone => (running = 1 /\ numWaiting = 0)

VARIABLES i, pending, owns, holds

vars == << callsParallel, hasPost, running, numWaiting, sending, started, 
           isParallel, barrier, chan, pc, stack, i, pending, owns, holds >>

ProcSet == (Nodes)

Init == (* Global variables *)
        /\ callsParallel \in {f \in [Nodes -> BOOLEAN] : ~f[Root] /\ \A n \in Policy : ~f[n]}
        /\ hasPost \in {f \in [Nodes -> BOOLEAN] :
                          (\A n \in Policy : ~f[n]) /\ (NoPost => \A n \in Nodes : ~f[n])}
        /\ running = 1
        /\ numWaiting = 0
        /\ sending = [n \in Nodes |-> FALSE]
        /\ started = [n \in Nodes |-> n = Root]
        /\ isParallel = [n \in Nodes |-> FALSE]
        /\ barrier = [n \in Nodes |-> FALSE]
        /\ chan = [n \in Nodes |-> 0]
        (* Process node *)
        /\ i = [self \in Nodes |-> 1]
        /\ pending = [self \in Nodes |-> {}]
        /\ owns = [self \in Nodes |-> FALSE]
        /\ holds = [self \in Nodes |-> TRUE]
        /\ stack = [self \in ProcSet |-> << >>]
        /\ pc = [self \in ProcSet |-> "Start"]

WP(self) == /\ pc[self] = "WP"
            /\ IF running < Max
                  THEN /\ running' = running + 1
                       /\ pc' = [pc EXCEPT ![self] = Head(stack[self]).pc]
                       /\ stack' = [stack EXCEPT ![self] = Tail(stack[self])]
                       /\ UNCHANGED numWaiting
                  ELSE /\ numWaiting' = numWaiting + 1
                       /\ pc' = [pc EXCEPT ![self] = "WPRecv"]
                       /\ UNCHANGED << running, stack >>
            /\ UNCHANGED << callsParallel, hasPost, sending, started, 
                            isParallel, barrier, chan, i, pending, owns, holds >>

WPRecv(self) == /\ pc[self] = "WPRecv"
                /\ \E s \in {p \in Nodes : sending[p]}:
                     sending' = [sending EXCEPT ![s] = FALSE]
                /\ pc' = [pc EXCEPT ![self] = Head(stack[self]).pc]
                /\ stack' = [stack EXCEPT ![self] = Tail(stack[self])]
                /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                started, isParallel, barrier, chan, i, pending, 
                                owns, holds >>

WaitParallel(self) == WP(self) \/ WPRecv(self)

RL(self) == /\ pc[self] = "RL"
            /\ IF numWaiting = 0
                  THEN /\ running' = running - 1
                       /\ pc' = [pc EXCEPT ![self] = Head(stack[self]).pc]
                       /\ stack' = [stack EXCEPT ![self] = Tail(stack[self])]
                       /\ UNCHANGED << numWaiting, sending >>
                  ELSE /\ numWaiting' = numWaiting - 1
                       /\ sending' = [sending EXCEPT ![self] = TRUE]
                       /\ pc' = [pc EXCEPT ![self] = "RLSent"]
                       /\ UNCHANGED << running, stack >>
            /\ UNCHANGED << callsParallel, hasPost, started, isParallel, 
                            barrier, chan, i, pending, owns, holds >>

RLSent(self) == /\ pc[self] = "RLSent"
                /\ ~sending[self]
                /\ pc' = [pc EXCEPT ![self] = Head(stack[self]).pc]
                /\ stack' = [stack EXCEPT ![self] = Tail(stack[self])]
                /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                sending, started, isParallel, barrier, chan, i, 
                                pending, owns, holds >>

Release(self) == RL(self) \/ RLSent(self)

Start(self) == /\ pc[self] = "Start"
               /\ started[self]
               /\ pc' = [pc EXCEPT ![self] = "Par"]
               /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                               sending, started, isParallel, barrier, chan, 
                               stack, i, pending, owns, holds >>

Par(self) == /\ pc[self] = "Par"
             /\ IF callsParallel[self]
                   THEN /\ IF self \in Attempt
                              THEN /\ isParallel' = [isParallel EXCEPT ![self] = TRUE, ![Parent[self]] = TRUE]
                              ELSE /\ isParallel' = [isParallel EXCEPT ![self] = TRUE]
                        /\ pc' = [pc EXCEPT ![self] = "ParSend"]
                   ELSE /\ pc' = [pc EXCEPT ![self] = "Body"]
                        /\ UNCHANGED isParallel
             /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                             sending, started, barrier, chan, stack, i, 
                             pending, owns, holds >>

ParSend(self) == /\ pc[self] = "ParSend"
                 /\ chan' = [chan EXCEPT ![Owner(self)] = 1]
                 /\ pc' = [pc EXCEPT ![self] = "ParAck"]
                 /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                 sending, started, isParallel, barrier, stack, 
                                 i, pending, owns, holds >>

ParAck(self) == /\ pc[self] = "ParAck"
                /\ chan[Owner(self)] = 0
                /\ pc' = [pc EXCEPT ![self] = "ParBar"]
                /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                sending, started, isParallel, barrier, chan, 
                                stack, i, pending, owns, holds >>

ParBar(self) == /\ pc[self] = "ParBar"
                /\ barrier[Parent[Owner(self)]]
                /\ pc' = [pc EXCEPT ![self] = "ParWait"]
                /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                sending, started, isParallel, barrier, chan, 
                                stack, i, pending, owns, holds >>

ParWait(self) == /\ pc[self] = "ParWait"
                 /\ stack' = [stack EXCEPT ![self] = << [ procedure |->  "WaitParallel",
                                                          pc        |->  "Body" ] >>
                                                      \o stack[self]]
                 /\ pc' = [pc EXCEPT ![self] = "WP"]
                 /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                 sending, started, isParallel, barrier, chan, 
                                 i, pending, owns, holds >>

Body(self) == /\ pc[self] = "Body"
              /\ TRUE
              /\ pc' = [pc EXCEPT ![self] = "Kid"]
              /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                              sending, started, isParallel, barrier, chan, 
                              stack, i, pending, owns, holds >>

Kid(self) == /\ pc[self] = "Kid"
             /\ IF i[self] <= Len(Kids[self])
                   THEN /\ started' = [started EXCEPT ![Kids[self][i[self]]] = TRUE]
                        /\ pc' = [pc EXCEPT ![self] = "KidRecv"]
                   ELSE /\ pc' = [pc EXCEPT ![self] = "Fin"]
                        /\ UNCHANGED started
             /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                             sending, isParallel, barrier, chan, stack, i, 
                             pending, owns, holds >>

KidRecv(self) == /\ pc[self] = "KidRecv"
                 /\ chan[Kids[self][i[self]]] = 1
                 /\ chan' = [chan EXCEPT ![Kids[self][i[self]]] = 0]
                 /\ i' = [i EXCEPT ![self] = i[self] + 1]
                 /\ pc' = [pc EXCEPT ![self] = "Kid"]
                 /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                 sending, started, isParallel, barrier, stack, 
                                 pending, owns, holds >>

Fin(self) == /\ pc[self] = "Fin"
             /\ pending' = [pending EXCEPT ![self] = IF self \in Policy THEN {} ELSE {c \in Range(Kids[self]) : isParallel[c]}]
             /\ owns' = [owns EXCEPT ![self] = isParallel[self] /\ self \notin Attempt]
             /\ pc' = [pc EXCEPT ![self] = "FinA"]
             /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                             sending, started, isParallel, barrier, chan, 
                             stack, i, holds >>

FinA(self) == /\ pc[self] = "FinA"
              /\ IF pending[self] # {}
                    THEN /\ stack' = [stack EXCEPT ![self] = << [ procedure |->  "Release",
                                                                  pc        |->  "FBar" ] >>
                                                              \o stack[self]]
                         /\ pc' = [pc EXCEPT ![self] = "RL"]
                         /\ holds' = holds
                    ELSE /\ IF ~Fixed /\ owns[self]
                               THEN /\ holds' = [holds EXCEPT ![self] = FALSE]
                                    /\ stack' = [stack EXCEPT ![self] = << [ procedure |->  "Release",
                                                                             pc        |->  "PostChk" ] >>
                                                                         \o stack[self]]
                                    /\ pc' = [pc EXCEPT ![self] = "RL"]
                               ELSE /\ pc' = [pc EXCEPT ![self] = "PostChk"]
                                    /\ UNCHANGED << stack, holds >>
              /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                              sending, started, isParallel, barrier, chan, i, 
                              pending, owns >>

FBar(self) == /\ pc[self] = "FBar"
              /\ barrier' = [barrier EXCEPT ![self] = TRUE]
              /\ pc' = [pc EXCEPT ![self] = "FWait"]
              /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                              sending, started, isParallel, chan, stack, i, 
                              pending, owns, holds >>

FWait(self) == /\ pc[self] = "FWait"
               /\ IF pending[self] # {}
                     THEN /\ \E c \in {k \in pending[self] : chan[k] = 1}:
                               /\ chan' = [chan EXCEPT ![c] = 0]
                               /\ pending' = [pending EXCEPT ![self] = pending[self] \ {c}]
                          /\ pc' = [pc EXCEPT ![self] = "FWait"]
                     ELSE /\ pc' = [pc EXCEPT ![self] = "FTake"]
                          /\ UNCHANGED << chan, pending >>
               /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                               sending, started, isParallel, barrier, stack, i, 
                               owns, holds >>

FTake(self) == /\ pc[self] = "FTake"
               /\ IF (Fixed /\ (~owns[self] \/ hasPost[self])) \/ (~Fixed /\ ~isParallel[self])
                     THEN /\ stack' = [stack EXCEPT ![self] = << [ procedure |->  "WaitParallel",
                                                                   pc        |->  "PostChk" ] >>
                                                               \o stack[self]]
                          /\ pc' = [pc EXCEPT ![self] = "WP"]
                          /\ holds' = holds
                     ELSE /\ holds' = [holds EXCEPT ![self] = FALSE]
                          /\ pc' = [pc EXCEPT ![self] = "PostChk"]
                          /\ stack' = stack
               /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                               sending, started, isParallel, barrier, chan, i, 
                               pending, owns >>

PostChk(self) == /\ pc[self] = "PostChk"
                 /\ IF hasPost[self]
                       THEN /\ pc' = [pc EXCEPT ![self] = "Post"]
                       ELSE /\ pc' = [pc EXCEPT ![self] = "FEnd"]
                 /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                 sending, started, isParallel, barrier, chan, 
                                 stack, i, pending, owns, holds >>

Post(self) == /\ pc[self] = "Post"
              /\ IF Misuse /\ ~isParallel[self] /\ self # Root /\ self \notin Attempt
                    THEN /\ isParallel' = [isParallel EXCEPT ![self] = TRUE]
                         /\ pc' = [pc EXCEPT ![self] = "MisSend"]
                    ELSE /\ pc' = [pc EXCEPT ![self] = "PostEnd"]
                         /\ UNCHANGED isParallel
              /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                              sending, started, barrier, chan, stack, i, 
                              pending, owns, holds >>

MisSend(self) == /\ pc[self] = "MisSend"
                 /\ chan' = [chan EXCEPT ![self] = 1]
                 /\ pc' = [pc EXCEPT ![self] = "MisAck"]
                 /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                 sending, started, isParallel, barrier, stack, 
                                 i, pending, owns, holds >>

MisAck(self) == /\ pc[self] = "MisAck"
                /\ chan[self] = 0
                /\ pc' = [pc EXCEPT ![self] = "MisBar"]
                /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                sending, started, isParallel, barrier, chan, 
                                stack, i, pending, owns, holds >>

MisBar(self) == /\ pc[self] = "MisBar"
                /\ barrier[Parent[self]]
                /\ pc' = [pc EXCEPT ![self] = "MisWait"]
                /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                sending, started, isParallel, barrier, chan, 
                                stack, i, pending, owns, holds >>

MisWait(self) == /\ pc[self] = "MisWait"
                 /\ stack' = [stack EXCEPT ![self] = << [ procedure |->  "WaitParallel",
                                                          pc        |->  "PostEnd" ] >>
                                                      \o stack[self]]
                 /\ pc' = [pc EXCEPT ![self] = "WP"]
                 /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                 sending, started, isParallel, barrier, chan, 
                                 i, pending, owns, holds >>

PostEnd(self) == /\ pc[self] = "PostEnd"
                 /\ TRUE
                 /\ pc' = [pc EXCEPT ![self] = "FEnd"]
                 /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                                 sending, started, isParallel, barrier, chan, 
                                 stack, i, pending, owns, holds >>

FEnd(self) == /\ pc[self] = "FEnd"
              /\ IF Fixed /\ owns[self] /\ holds[self]
                    THEN /\ stack' = [stack EXCEPT ![self] = << [ procedure |->  "Release",
                                                                  pc        |->  "FDone" ] >>
                                                              \o stack[self]]
                         /\ pc' = [pc EXCEPT ![self] = "RL"]
                    ELSE /\ pc' = [pc EXCEPT ![self] = "FDone"]
                         /\ stack' = stack
              /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                              sending, started, isParallel, barrier, chan, i, 
                              pending, owns, holds >>

FDone(self) == /\ pc[self] = "FDone"
               /\ IF self # Root
                     THEN /\ chan' = [chan EXCEPT ![self] = 1]
                          /\ pc' = [pc EXCEPT ![self] = "FAck"]
                     ELSE /\ pc' = [pc EXCEPT ![self] = "Done"]
                          /\ chan' = chan
               /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                               sending, started, isParallel, barrier, stack, i, 
                               pending, owns, holds >>

FAck(self) == /\ pc[self] = "FAck"
              /\ chan[self] = 0
              /\ pc' = [pc EXCEPT ![self] = "Done"]
              /\ UNCHANGED << callsParallel, hasPost, running, numWaiting, 
                              sending, started, isParallel, barrier, chan, 
                              stack, i, pending, owns, holds >>

node(self) == Start(self) \/ Par(self) \/ ParSend(self) \/ ParAck(self)
                 \/ ParBar(self) \/ ParWait(self) \/ Body(self)
                 \/ Kid(self) \/ KidRecv(self) \/ Fin(self) \/ FinA(self)
                 \/ FBar(self) \/ FWait(self) \/ FTake(self)
                 \/ PostChk(self) \/ Post(self) \/ MisSend(self)
                 \/ MisAck(self) \/ MisBar(self) \/ MisWait(self)
                 \/ PostEnd(self) \/ FEnd(self) \/ FDone(self)
                 \/ FAck(self)

(* Allow infinite stuttering to prevent deadlock on termination. *)
Terminating == /\ \A self \in ProcSet: pc[self] = "Done"
               /\ UNCHANGED vars

Next == (\E self \in ProcSet: WaitParallel(self) \/ Release(self))
           \/ (\E self \in Nodes: node(self))
           \/ Terminating

Spec == /\ Init /\ [][Next]_vars
        /\ WF_vars(Next)
        /\ \A self \in Nodes : /\ WF_vars(node(self))
                               /\ WF_vars(WaitParallel(self))
                               /\ WF_vars(Release(self))

Termination == <>(\A self \in ProcSet: pc[self] = "Done")

\* END TRANSLATION
=============================================================================
