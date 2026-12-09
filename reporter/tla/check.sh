#!/usr/bin/env bash
# Checks the model in this directory with TLC, in a temporary copy.
#
# Usage: check.sh <tla2tools.jar>              run TLC on every configuration below
#        check.sh <tla2tools.jar> translation  check that the translation in Slots.tla is up to date
#
# Needs java on PATH.
set -u

if [ $# -lt 1 ] || [ $# -gt 2 ] || [ ! -f "$1" ] || [ "${2-translation}" != "translation" ]; then
  echo "usage: $0 <tla2tools.jar> [translation]" >&2
  exit 2
fi
# Not "command -v": macOS has a java that only says that no Java is installed.
if ! java -version > /dev/null 2>&1; then
  echo "$0: cannot run java" >&2
  exit 2
fi
jar=$(cd "$(dirname "$1")" && pwd)/$(basename "$1")
dir=$(cd "$(dirname "$0")" && pwd)
work=$(mktemp -d)
trap 'rm -r "$work"' EXIT
cp "$dir"/*.tla "$work"/
cd "$work" || exit 1

if [ "${2:-}" = "translation" ]; then
  if ! java -cp "$jar" pcal.trans -nocfg Slots.tla > pcal.log 2>&1; then
    cat pcal.log
    exit 1
  fi
  if ! cmp -s Slots.tla "$dir/Slots.tla"; then
    echo "The translation in Slots.tla does not match its algorithm. Run:"
    echo "  java -cp <tla2tools.jar> pcal.trans -nocfg Slots.tla"
    exit 1
  fi
  echo "The translation in Slots.tla is up to date."
  exit 0
fi

# One configuration per line:
#   module  Max  Fixed  NoPost  Misuse  checks  expected result
# checks is what TLC checks, joined with "+": an invariant, Termination, or deadlock. "all"
# stands for the three invariants and deadlock.
# Fixed = FALSE is the code before scenarigo#899 and Misuse = TRUE an unsupported use of
# Parallel. Their rows expect an error, at least one row for each thing that TLC checks: a
# check that never fails would check nothing. Such a row checks only what it expects to
# fail: TLC reports the first error that it reaches, and some of these configurations break
# more than one check.
configs='
MCPlain 1 TRUE  FALSE FALSE all             pass
MCPlain 2 TRUE  FALSE FALSE all+Termination pass
MCPlain 3 TRUE  FALSE FALSE all             pass
MCRetry 1 TRUE  FALSE FALSE all             pass
MCRetry 2 TRUE  FALSE FALSE all+Termination pass
MCRetry 3 TRUE  FALSE FALSE all             pass
MCDeep  1 TRUE  FALSE FALSE all             pass
MCDeep  2 TRUE  FALSE FALSE all             pass
MCDeep  3 TRUE  FALSE FALSE all             pass
MCPlain 1 FALSE FALSE FALSE SlotInv         SlotInv
MCPlain 2 FALSE FALSE FALSE SlotInv         SlotInv
MCRetry 2 FALSE TRUE  FALSE CountInv        CountInv
MCRetry 2 FALSE TRUE  FALSE FinalInv        FinalInv
MCPlain 1 TRUE  FALSE TRUE  deadlock        deadlock
MCPlain 2 TRUE  FALSE TRUE  deadlock        deadlock
MCRetry 1 TRUE  FALSE TRUE  Termination     Termination
'

java -version 2>&1 | head -1
version=
failed=0
while read -r module max fixed nopost misuse checks expected; do
  [ -z "$module" ] && continue
  name="${module}_max${max}_fixed${fixed}_nopost${nopost}_misuse${misuse}_${checks//+/-}"
  invariants=
  properties=
  # TLC checks for deadlock unless it gets this flag.
  nodeadlock=-deadlock
  for check in ${checks//+/ }; do
    case "$check" in
      all)
        invariants="CountInv SlotInv FinalInv"
        nodeadlock=
        ;;
      deadlock) nodeadlock= ;;
      Termination) properties=Termination ;;
      *) invariants="$invariants $check" ;;
    esac
  done
  if [ -z "$invariants$properties" ] && [ -n "$nodeadlock" ]; then
    echo "FAIL  $name: the row checks nothing"
    failed=1
    continue
  fi
  {
    echo "SPECIFICATION Spec"
    echo "CONSTANTS"
    echo "  Nodes <- MCNodes"
    echo "  Root = \"root\""
    echo "  None = None"
    echo "  Parent <- MCParent"
    echo "  Kids <- MCKids"
    echo "  Policy <- MCPolicy"
    echo "  Attempt <- MCAttempt"
    echo "  Max = $max"
    echo "  Fixed = $fixed"
    echo "  NoPost = $nopost"
    echo "  Misuse = $misuse"
    [ -n "$invariants" ] && echo "INVARIANTS $invariants"
    [ -n "$properties" ] && echo "PROPERTY $properties"
  } > "$name.cfg"
  java -XX:+UseParallelGC -cp "$jar" tlc2.TLC -workers auto ${nodeadlock:+"$nodeadlock"} \
    -metadir "$work/meta/$name" \
    -config "$name.cfg" "$module" > "$name.log" 2>&1
  if [ -z "$version" ]; then
    version=$(grep -m1 '^TLC2 Version' "$name.log")
    echo "$version"
  fi
  if grep -q '^Model checking completed. No error has been found.' "$name.log"; then
    result=pass
  elif grep -q '^Error: Deadlock reached.' "$name.log"; then
    result=deadlock
  elif grep -q '^Error: Invariant .* is violated.' "$name.log"; then
    result=$(sed -n 's/^Error: Invariant \(.*\) is violated\.$/\1/p' "$name.log" | head -1)
  elif grep -qE '^Error: Temporal propert(ies were|y Termination was) violated\.' "$name.log"; then
    # TLC 1.7.4 does not name the property. Termination is the only one.
    result=Termination
  else
    result=error
  fi
  states=$(sed -n 's/^[0-9]* states generated, \([0-9]*\) distinct states found.*/\1/p' "$name.log" | tail -1)
  if [ "$result" = "$expected" ]; then
    echo "ok    $name: $result (${states:-?} distinct states)"
  else
    echo "FAIL  $name: expected $expected but got $result"
    tail -40 "$name.log"
    failed=1
  fi
done <<< "$configs"
exit "$failed"
