#!/usr/bin/env bash
# Checks with TLC that recorded runs of the reporter are behaviours of the model, in a
# temporary copy. TestParallel_ModelTrees writes the runs, as trace modules, to the directory
# that SCENARIGO_TLA_TRACE_DIR names.
#
# Usage: trace.sh <tla2tools.jar> <directory of the trace modules>
#
# Needs java on PATH.
set -u
# sort and comm have to agree on the order of the names.
export LC_ALL=C

if [ $# -ne 2 ] || [ ! -f "$1" ] || [ ! -d "$2" ]; then
  echo "usage: $0 <tla2tools.jar> <directory of the trace modules>" >&2
  exit 2
fi
# Not "command -v": macOS has a java that only says that no Java is installed.
if ! java -version > /dev/null 2>&1; then
  echo "$0: cannot run java" >&2
  exit 2
fi
jar=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
traces=$(cd -- "$2" && pwd) || exit 2
dir=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
cp "$dir/Slots.tla" "$dir/SlotsTrace.tla" "$work"/
cd "$work" || exit 1

cat > trace.cfg << 'EOF'
SPECIFICATION TraceSpec
CONSTANTS
  Nodes <- TNodes
  Root = "root"
  None = None
  Parent <- TParent
  Kids <- TKids
  Policy <- TPolicy
  Attempt <- TAttempt
  Max <- TMax
  Fixed = TRUE
  NoPost = FALSE
  Misuse = FALSE
  Runs <- TRuns
EOF

# A module has one run more than the test took: the first run without its last event, whose
# name ends like this. The model has to reject it.
rejected_suffix=' without its last event'

java -version 2>&1 | head -1
modules=0
failed=0
for trace in "$traces"/Trace_*.tla; do
  [ -e "$trace" ] || continue
  modules=$((modules + 1))
  module=$(basename "$trace" .tla)
  cp "$trace" "$module.tla"
  # TLC guesses the steps that are not in a trace. A wrong guess ends in a state without a
  # next step, so the check for deadlock is off.
  if ! java -XX:+UseParallelGC -cp "$jar" tlc2.TLC -workers auto -deadlock \
    -metadir "$work/meta/$module" -config trace.cfg "$module" > "$module.log" 2>&1 ||
    ! grep -Fqx 'Model checking completed. No error has been found.' "$module.log"; then
    echo "FAIL  $module: TLC ended with an error"
    grep -v '^"accepted ' "$module.log" | tail -20
    failed=1
    continue
  fi
  sed -n 's/^  \[name |-> "\(.*\)",$/\1/p' "$module.tla" | sort > "$module.all"
  sed -n 's/^"accepted \(.*\)"$/\1/p' "$module.log" | sort -u > "$module.accepted"
  grep -v -- "$rejected_suffix\$" "$module.all" > "$module.runs"
  grep -- "$rejected_suffix\$" "$module.all" > "$module.to-reject"
  comm -23 "$module.runs" "$module.accepted" > "$module.rejected"
  comm -12 "$module.to-reject" "$module.accepted" > "$module.accepted-wrongly"
  runs=$(wc -l < "$module.runs" | tr -d ' ')
  rejected=$(wc -l < "$module.rejected" | tr -d ' ')
  if [ "$runs" -eq 0 ]; then
    echo "FAIL  $module: no run"
    failed=1
  elif [ ! -s "$module.to-reject" ]; then
    echo "FAIL  $module: no run that the model has to reject"
    failed=1
  elif [ -s "$module.accepted-wrongly" ]; then
    echo "FAIL  $module: the model accepts a run that it has to reject"
    head -5 "$module.accepted-wrongly" | sed 's/^/        /'
    failed=1
  elif [ "$rejected" -ne 0 ]; then
    echo "FAIL  $module: $rejected of $runs runs are not behaviours of the model"
    head -5 "$module.rejected" | sed 's/^/        /'
    echo "        The events of a run are in $trace, under its name."
    failed=1
  else
    echo "ok    $module: $runs of $runs runs are behaviours of the model"
  fi
done
if [ "$modules" -eq 0 ]; then
  echo "FAIL  no trace module in $traces"
  exit 1
fi
exit "$failed"
