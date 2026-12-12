#!/usr/bin/env bash
# Regenerates the 0.1.x fixtures of the teardown gate, internal/commands/testdata/oldpin/v*/:
# what v0.1.0 and v0.1.0-rc.3 answer to five commands (#210 step 3b):
#   contract             teardown run --contract
#   help                 --help
#   version              --version
#   teardown-run-help    teardown run --help
#   worktree-remove-help worktree remove --help
# The gate's tests feed the first to the probe, and TestOldPinFixtures checks
# that the 0.1.x path is the one it takes and that every flag the gate hands a
# 0.1.x pin is in the last.
#
# Usage:
#   regenerate.sh --dir DIR [--offline]
#       DIR holds each release as `release-smoke.sh fetch-old --dir DIR/v0.1.0`
#       leaves v0.1.0 (DIR/v0.1.0/dl/<archive>, DIR/v0.1.0/bin/treerig) and, for
#       v0.1.0-rc.3, DIR/v0.1.0-rc.3/dl/<archive> with DIR/v0.1.0-rc.3/bin/treerig.
#       Without --offline the script downloads whatever is missing (network).
#       Either way it checks each archive against the SHA-256 in that
#       directory's release.txt, and the binary against the archive, before it
#       runs anything. v0.1.0's is also checked against the old_sha256 that
#       .github/scripts/release-smoke.sh commits.
#
# Needs curl (to download), tar, and a linux_amd64 machine: the fixtures are
# linux_amd64 recordings, and the SHA-256 in release.txt is that platform's
# archive. It never touches ~/.treerig: the binaries run only with the five
# commands above, with an empty environment, under a scratch directory. The
# recordings are written to the scratch directory and moved into the tree only
# after both releases succeeded (see the last step for what a failure there
# leaves).

set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd -P)
repo=$(cd "$here/../../../.." && pwd -P)
smoke=$repo/.github/scripts/release-smoke.sh
base=https://github.com/sofired/treerig/releases/download

die() {
  echo "regenerate: $*" >&2
  exit 1
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

dir='' offline=0
while [ $# -gt 0 ]; do
  case $1 in
    --dir) [ $# -ge 2 ] || die "--dir needs a value"; dir=$2; shift 2 ;;
    --offline) offline=1; shift ;;
    -h | --help) sed -n '2,/^set -e/p' "$0" | sed '$d'; exit 0 ;;
    *) die "unknown option '$1'" ;;
  esac
done
[ -n "$dir" ] || die "needs --dir DIR"
# The script changes directory, so a relative path is made absolute first.
case $dir in /*) ;; *) dir=$PWD/$dir ;; esac

case "$(uname -s) $(uname -m)" in
  "Linux x86_64" | "Linux amd64") ;;
  *) die "the fixtures are linux_amd64 recordings (release.txt holds that platform's archive hash, and the binary runs here): this is $(uname -s) $(uname -m)" ;;
esac

# field <file> <name>: the value of a `name value` line.
field() { sed -n "s/^$2 \\(.*\\)\$/\\1/p" "$1" | head -n 1; }

scratch=$(mktemp -d "${TMPDIR:-/tmp}/oldpin.XXXXXX")
trap 'rm -rf "$scratch" "$here/v0.1.0.new" "$here/v0.1.0-rc.3.new"' EXIT
scratch=$(cd "$scratch" && pwd -P)
case $scratch in "${HOME:-/nonexistent}"/.treerig*) die "scratch root $scratch is under ~/.treerig" ;; esac
mkdir -p "$scratch/home" "$scratch/treerig" "$scratch/tmp" "$scratch/cwd" "$scratch/out"

# record <binary> <fixture directory> <name> <expected exit> <arguments...>:
# runs the binary with nothing from the caller's environment and writes
# <name>/{exit,stdout,stderr}. Any other exit status stops the script before the
# tree is touched: a binary that cannot run at all (a noexec --dir, say) must
# not replace the recordings.
record() {
  binary=$1 out=$2 name=$3 expected=$4
  shift 4
  mkdir -p "$out/$name"
  status=0
  (cd "$scratch/cwd" && env -i PATH=/usr/bin:/bin HOME="$scratch/home" TREERIG_HOME="$scratch/treerig" TMPDIR="$scratch/tmp" \
    "$binary" "$@" >"$out/$name/stdout" 2>"$out/$name/stderr") || status=$?
  printf '%s\n' "$status" >"$out/$name/exit"
  [ "$status" -eq "$expected" ] || die "$binary $* exited $status, not $expected: $(head -c 200 "$out/$name/stderr")"
}

for tag in v0.1.0 v0.1.0-rc.3; do
  src=$here/$tag
  out=$scratch/out/$tag
  mkdir -p "$out"
  [ -f "$src/release.txt" ] || die "no $src/release.txt"
  [ "$(field "$src/release.txt" tag)" = "$tag" ] || die "$src/release.txt names another tag"
  archive=$(field "$src/release.txt" archive)
  want=$(field "$src/release.txt" sha256)
  [ -n "$archive" ] || die "$src/release.txt needs an archive"
  printf '%s' "$want" | grep -Eq '^[0-9a-f]{64}$' || die "$src/release.txt needs a sha256"
  if [ "$tag" = v0.1.0 ]; then
    committed=$(sed -n 's/^ *linux_amd64) echo \([0-9a-f]\{64\}\) ;;$/\1/p' "$smoke" | head -n 1)
    [ "$committed" = "$want" ] || die "release.txt's sha256 for v0.1.0 is not the old_sha256 release-smoke.sh commits"
  fi
  work=$dir/$tag
  mkdir -p "$work/dl" "$work/bin" || die "cannot create $work/dl and $work/bin"
  if [ ! -f "$work/dl/$archive" ] || [ "$(sha256_of "$work/dl/$archive")" != "$want" ]; then
    [ "$offline" -eq 0 ] || die "no $archive with sha256 $want in $work/dl (--offline)"
    command -v curl >/dev/null 2>&1 || die "curl is required"
    rm -f "$work/dl/$archive.part"
    curl --fail --silent --show-error --location --proto '=https' --proto-redir '=https' --max-time 300 \
      -o "$work/dl/$archive.part" "$base/$tag/$archive"
    mv "$work/dl/$archive.part" "$work/dl/$archive"
  fi
  [ "$(sha256_of "$work/dl/$archive")" = "$want" ] || die "$work/dl/$archive is not the $tag archive (want sha256 $want)"
  tar xzf "$work/dl/$archive" -C "$work/bin" treerig
  chmod 755 "$work/bin/treerig"
  tar xzOf "$work/dl/$archive" treerig | cmp -s - "$work/bin/treerig" || die "$work/bin/treerig is not the treerig inside $archive"
  echo "$tag $archive: sha256 $want"

  record "$work/bin/treerig" "$out" contract 1 teardown run --contract
  record "$work/bin/treerig" "$out" help 0 --help
  record "$work/bin/treerig" "$out" version 0 --version
  record "$work/bin/treerig" "$out" teardown-run-help 0 teardown run --help
  record "$work/bin/treerig" "$out" worktree-remove-help 0 worktree remove --help
done

# Both releases' recordings are staged beside the tree's own first, and moved
# in only when every copy succeeded. The moves themselves are not atomic: a
# failure among them leaves a mix that `git status` shows.
names='contract help version teardown-run-help worktree-remove-help'
for tag in v0.1.0 v0.1.0-rc.3; do
  rm -rf "${here:?}/$tag.new"
  mkdir "$here/$tag.new" || die "cannot create $here/$tag.new"
  for name in $names; do
    cp -R "$scratch/out/$tag/$name" "$here/$tag.new/$name" || die "cannot copy $name of $tag into $here"
  done
done
for tag in v0.1.0 v0.1.0-rc.3; do
  for name in $names; do
    rm -rf "${here:?}/$tag/$name"
    mv "$here/$tag.new/$name" "$here/$tag/$name"
  done
  rmdir "$here/$tag.new"
  echo "wrote $here/$tag"
done
