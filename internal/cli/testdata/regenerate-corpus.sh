#!/usr/bin/env bash
# Regenerates a version directory of the state corpus, internal/cli/testdata/v<X>/:
# the state a treerig build wrote, read back on every pull request by
# TestV010StateCorpus (#277).
#
# It runs a treerig binary against the shell fake Docker of
# internal/cli/testdata/fakedocker, in scratch roots, then copies the state out
# and scrubs what would change on every run (the scratch path, UUIDs, ports,
# timestamps, process identity) to fixed values.
#
# Usage:
#   regenerate-corpus.sh --dir DIR [--offline]
#       v0.1.0, from the release binary. DIR holds the release for this
#       platform, as `release-smoke.sh fetch-old --dir DIR` leaves it
#       (DIR/dl/<archive>, DIR/bin/treerig) or with the archive beside bin/.
#       Without --offline the script runs that fetch first (network). Either way
#       it checks the archive against the SHA-256 release-smoke.sh commits, and
#       the binary against the archive, before it runs anything.
#   regenerate-corpus.sh --binary PATH --version LABEL
#       testdata/v<LABEL>/ from any binary: a migration's own build, made in
#       the repository root with
#       `go build -o "$PWD/treerig-next" -ldflags "-X github.com/sofired/treerig/internal/brand.Version=LABEL" ./cmd/treerig`
#       and passed as `--binary "$PWD/treerig-next"`, adds the next version's directory; after that version is tagged,
#       whoever cut the release reruns this on the release binary, by hand.
#
# Needs git, python3 and a Unix with flock-compatible locking (Linux or macOS),
# and makes the corpus on linux_amd64 only (the teardown pin holds that
# platform's header). It never touches ~/.treerig: every root is under a scratch
# directory (TMPDIR, or the system's).

set -euo pipefail

here=$(cd "$(dirname "$0")" && pwd -P)
repo=$(cd "$here/../../.." && pwd -P)
fakedocker=$here/fakedocker/docker
smoke=$repo/.github/scripts/release-smoke.sh

# The identities the corpus is scrubbed to: the ones testdata/output uses, and
# the tests' fixtureRepo and fixtureWt.
repo_id=a08b4892-5111-49f1-a47a-5ab988c7f676
wt_id=2b41d9d4-ed88-49c1-be9c-5439bdf6a431

die() {
  echo "regenerate-corpus: $*" >&2
  exit 1
}

sha256_of() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | cut -d' ' -f1
  else
    shasum -a 256 "$1" | cut -d' ' -f1
  fi
}

dir='' offline=0 binary='' version=''
while [ $# -gt 0 ]; do
  case $1 in
    --dir) [ $# -ge 2 ] || die "--dir needs a value"; dir=$2; shift 2 ;;
    --offline) offline=1; shift ;;
    --binary) [ $# -ge 2 ] || die "--binary needs a value"; binary=$2; shift 2 ;;
    --version) [ $# -ge 2 ] || die "--version needs a value"; version=$2; shift 2 ;;
    -h | --help) sed -n '2,/^set -e/p' "$0" | sed '$d'; exit 0 ;;
    *) die "unknown option '$1'" ;;
  esac
done

# The script changes directory, so a relative path is made absolute first.
case $dir in '' | /*) ;; *) dir=$PWD/$dir ;; esac
case $binary in '' | /*) ;; *) binary=$PWD/$binary ;; esac

case $(uname -s) in Linux) os=linux ;; Darwin) os=darwin ;; *) die "unsupported OS $(uname -s)" ;; esac
case $(uname -m) in x86_64 | amd64) arch=amd64 ;; arm64 | aarch64) arch=arm64 ;; *) die "unsupported CPU $(uname -m)" ;; esac
platform=${os}_${arch}
[ "$platform" = linux_amd64 ] || die "the corpus is made on linux_amd64 (its teardown pin holds that platform's header); this is $platform"

if [ -n "$binary" ]; then
  [ -n "$version" ] || die "--binary needs --version LABEL"
  [ -z "$dir" ] || die "--binary and --dir are two routes: pick one"
  case $version in [0-9]*) ;; *) die "--version is a release number such as 0.2.0, not '$version'" ;; esac
  old=$binary
  [ -x "$old" ] || die "no executable $old"
else
  [ -n "$dir" ] || die "needs --dir DIR (v0.1.0's release), or --binary PATH --version LABEL"
  version=0.1.0
  archive=treerig_0.1.0_${platform}.tar.gz
  if [ "$offline" -eq 0 ]; then
    "$smoke" fetch-old --dir "$dir"
  fi
  # The committed digest of the archive: the old_sha256 case in release-smoke.sh.
  want=$(sed -n "s/^ *${platform}) echo \([0-9a-f]\{64\}\) ;;\$/\1/p" "$smoke" | head -n 1)
  [ -n "$want" ] || die "release-smoke.sh commits no sha256 for $platform"
  archive_path=''
  for candidate in "$dir/dl/$archive" "$dir/$archive"; do
    if [ -f "$candidate" ]; then archive_path=$candidate; break; fi
  done
  [ -n "$archive_path" ] || die "no $archive in $dir (or $dir/dl)"
  [ "$(sha256_of "$archive_path")" = "$want" ] || die "$archive_path is not the v0.1.0 archive (want sha256 $want)"
  old=$dir/bin/treerig
  [ -x "$old" ] || die "no $old"
  tar xzOf "$archive_path" treerig | cmp -s - "$old" || die "$old is not the treerig inside $archive"
  echo "v0.1.0 $archive: sha256 $want"
fi
corpus=$here/v$version

work=$(mktemp -d "${TMPDIR:-/tmp}/corpus.XXXXXX")
work=$(cd "$work" && pwd -P)
case $work in "$HOME"/.treerig*) die "scratch root $work is under ~/.treerig" ;; esac
up_pid=''
cleanup() {
  status=$?
  if [ "$status" -ne 0 ] && [ -f "$work/state/argv" ]; then
    echo "the fake Docker's last calls:" >&2
    tail -n 6 "$work/state/argv" | cut -c1-300 >&2
  fi
  [ -z "$up_pid" ] || kill -KILL "$up_pid" 2>/dev/null || true
  rm -rf "$work"
  return "$status"
}
trap cleanup EXIT

home=$work/home
thome=$work/treerig-home
wt=$work/worktree
state=$work/state
mkdir -p "$home" "$thome" "$wt" "$state" "$work/bin"
# The treerig root and its settings.toml must be private to you, and a umask of
# 002 would leave them group-writable.
chmod 700 "$thome"
cp "$fakedocker" "$work/bin/docker"
chmod 755 "$work/bin/docker"

# The worktree: the corpus's own sources, in a fresh Git repository.
sources=$corpus/worktree
[ -f "$sources/treerig.toml" ] || sources=$here/v0.1.0/worktree
cp -R "$sources/." "$wt/"
rm -rf "$wt/git-treerig"
export HOME=$home TREERIG_HOME=$thome FAKE_STATE=$state FAKE_WORKTREE=$wt TMPDIR=$work
export PATH=$work/bin:$PATH GIT_CONFIG_GLOBAL=/dev/null GIT_CONFIG_SYSTEM=/dev/null GIT_CONFIG_NOSYSTEM=1
unset TREERIG_CONTROL_HOME TREERIG_ROUTER_PORT
git -C "$wt" init -q --initial-branch=feature/login .
# A port range of its own: a run never takes one a real worktree holds.
printf '[ports]\nrange = "30000-30999"\n' > "$thome/settings.toml"
chmod 600 "$thome/settings.toml"

cd "$wt"
echo "== up"
"$old" up
repo_old=$(ls "$thome/control-home/repositories")
wt_old=$(basename "$(ls "$thome/control-home/repositories/$repo_old/worktrees/"*.json)" .json)

echo "== a second up, killed while it holds the worktree lock"
# The lock's holder record as v0.1.0 writes it for a process that is running
# its command: copied while `compose up` parks in the fake daemon.
holder=$thome/control-home/locks/worktrees/$repo_old/$wt_old.holder
touch "$state/hang-up"
"$old" up >/dev/null 2>&1 &
up_pid=$!
held=''
for _ in $(seq 1 100); do
  if [ -f "$holder" ] && ! grep -q releasedAt "$holder" && grep -q "\"pid\":$up_pid," "$holder"; then
    cp "$holder" "$work/held.holder"
    held=1
    break
  fi
  sleep 0.2
done
[ -n "$held" ] || die "the second up never held the worktree lock"
kill -KILL "$up_pid"
wait "$up_pid" 2>/dev/null || true
up_pid=''
rm -f "$state/hang-up"
# The parked fake `compose up` outlives the killed treerig: wait until it has
# seen hang-up go and ended, so the next up never shares its state files.
gone=''
for _ in $(seq 1 100); do
  [ -e "$state/parked" ] || { gone=1; break; }
  sleep 0.2
done
[ -n "$gone" ] || die "the parked fake compose up never ended"
echo "== up again, which takes the dead holder's lock over"
"$old" up

echo "== backup"
"$old" backup "$work/bundle"

echo "== teardown pin"
# The pin takes only an executable of this platform (it reads the header), and
# the v0.1.0 binary is 11 MB, so a header-only ELF file stands in: pinning reads,
# hashes and stores it, and runs nothing from it. The corpus is made on
# linux_amd64, so that is the header.
{
  printf '\177ELF\002\001\001\000\000\000\000\000\000\000\000\000'
  printf '\002\000\076\000\001\000\000\000'                  # ET_EXEC, x86-64, version 1
  printf '\000\000\000\000\000\000\000\000'                  # entry
  printf '\000\000\000\000\000\000\000\000'                  # program headers
  printf '\000\000\000\000\000\000\000\000'                  # section headers
  printf '\000\000\000\000\100\000\070\000\000\000\100\000\000\000\000\000'
} > "$work/pinned-teardown"
chmod 755 "$work/pinned-teardown"
"$old" teardown pin --file "$work/pinned-teardown" --sha256 "$(sha256_of "$work/pinned-teardown")" --release "$version" --yes

# The state, copied out. What treerig derives on every run (route files, the
# router's stack file and index page, the override files) is not state.
out=$work/out
mkdir -p "$out/treerig-home/router" "$out/treerig-home/control-home" "$out/worktree/git-treerig"
cp "$thome/settings.toml" "$out/treerig-home/"
cp "$thome/router/state.json" "$thome/router/lock" "$thome/router/lock.holder" "$out/treerig-home/router/"
(cd "$thome/control-home" && find . -type f ! -name 'treerig.override.yaml' ! -path './shared-probe-*' -print) |
  while IFS= read -r file; do
    mkdir -p "$out/treerig-home/control-home/$(dirname "$file")"
    cp "$thome/control-home/$file" "$out/treerig-home/control-home/$file"
  done
# The Docker label format v0.1.0 stamped, as the override file it wrote says:
# the fake daemon answers with it, so a bump of stateformat.DockerLabel is read.
label=$(sed -n 's/.*"dev\.treerig\.format": *"\([0-9][0-9]*\)".*/\1/p' "$thome"/control-home/repositories/*/instances/*/treerig.override.yaml | head -n 1)
[ -n "$label" ] || die "no dev.treerig.format label in the override file"
printf 'format %s\n' "$label" > "$out/docker-label-format"
cp "$wt/.git/treerig/repository-id" "$wt/.git/treerig/worktree-id" "$out/worktree/git-treerig/"
cp -R "$work/bundle" "$out/backup"
mkdir -p "$out/held"
cp "$work/held.holder" "$out/held/worktree.holder"

# Scrub: the scratch path to FIXTURE, the UUIDs to the tests' own, and what
# varies between runs (ports, timestamps, process and machine identity) to
# fixed values the readers accept. The directory names carry the UUIDs too.
python3 -I - "$out" "$work" "$repo_old" "$wt_old" "$repo_id" "$wt_id" <<'PY'
import json, os, sys

out, work, repo_old, wt_old, repo_new, wt_new = sys.argv[1:]
ts = "2026-01-01T00:00:00.000Z"
ports = {"api": 30001, "mail": 30002}

def scrub_json(path, data):
    name = os.path.basename(path)
    if name.endswith(".holder"):
        data["pid"] = 4242
        data["host"] = "corpus-host"
        data["startedAt"] = "2026-01-01T00:00:00.000000000Z"
        if "releasedAt" in data:
            data["releasedAt"] = "2026-01-01T00:00:01.000000000Z"
        data["file"] = {"dev": 1, "ino": 1}
        data["machineId"] = "0" * 32
        data["bootId"] = "00000000-0000-0000-0000-000000000000"
        data["pidNs"] = "pid:[4026531836]"
        data["startTicks"] = 1
    elif os.path.dirname(path).endswith("/router") and name == "state.json":
        data["indexPort"], data["pingPort"] = 30901, 30902
    elif os.path.dirname(path).endswith("/worktrees") and "ports" in data:
        data["ports"] = {k: ports[k] for k in data["ports"]}
    elif os.path.dirname(path).endswith("/shared") and "ports" in data:
        data["ports"] = {k: 30003 + i for i, k in enumerate(sorted(data["ports"], key=int))}
    elif name == "pin.json":
        data["pinned_at"] = "2026-01-01T00:00:00Z"
    elif name == "index.json":
        data["updatedAt"] = ts
    return data

for root, _, names in os.walk(out):
    for name in names:
        path = os.path.join(root, name)
        with open(path, "rb") as f:
            raw = f.read()
        try:
            text = raw.decode("utf-8")
        except UnicodeDecodeError:
            continue
        text = text.replace(work, "FIXTURE").replace(repo_old, repo_new).replace(wt_old, wt_new)
        if name.endswith(".holder") or name.endswith(".json"):
            indent = None if name.endswith(".holder") else 2
            try:
                data = json.loads(text)
            except ValueError:
                data = None
            if isinstance(data, dict):
                text = json.dumps(scrub_json(path, data), indent=indent, separators=(",", ":") if indent is None else None) + "\n"
        with open(path, "w", encoding="utf-8") as f:
            f.write(text)

# Rename the directories and files named by a UUID, deepest first.
for root, dirs, names in os.walk(out, topdown=False):
    for name in dirs + names:
        new = name.replace(repo_old, repo_new).replace(wt_old, wt_new)
        if new != name:
            os.rename(os.path.join(root, name), os.path.join(root, new))
PY

# Replace the version directory's state (its worktree sources stay; a new
# version takes the sources of v0.1.0) with the new output.
mkdir -p "$corpus/worktree"
[ -f "$corpus/worktree/treerig.toml" ] || cp -R "$sources/." "$corpus/worktree/"
rm -rf "$corpus/treerig-home" "$corpus/backup" "$corpus/held" "$corpus/docker-label-format" "$corpus/worktree/git-treerig"
cp -R "$out/treerig-home" "$out/backup" "$out/held" "$out/docker-label-format" "$corpus/"
cp -R "$out/worktree/git-treerig" "$corpus/worktree/"
echo "wrote $corpus"
