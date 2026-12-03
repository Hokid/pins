#!/bin/sh
# Installs the tools for working on pins that are missing, after showing what it will do and asking first.
# Go goes into /usr/local/go, as go.dev/doc/install does. git-cliff and GoReleaser are their official release binaries,
# checksum-verified, in ~/.local/bin. tmux is optional and comes from the system package manager.
set -eu

# Pinned so this machine writes the same changelog as the release workflow, which pins git-cliff too.
GIT_CLIFF_VERSION=2.14.2
GORELEASER_VERSION=2.20.3

GO_ROOT=/usr/local/go
BIN_DIR=$HOME/.local/bin

fail() {
  echo "bootstrap: $*" >&2
  exit 1
}

yes=0
case ${1:-} in
  '') ;;
  --yes) yes=1 ;;
  *) echo "usage: scripts/bootstrap.sh [--yes]" >&2; exit 2 ;;
esac

cd "$(dirname "$0")/.."

case $(uname -s) in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) fail "pins is developed on Linux and macOS only" ;;
esac
case $(uname -m) in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) fail "no official builds for this CPU: $(uname -m)" ;;
esac
for tool in curl tar; do
  command -v "$tool" > /dev/null || fail "$tool is needed to download the tools; install it first"
done

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

# ask QUESTION: true for yes. --yes answers yes; without a terminal nobody can answer, so it refuses.
ask() {
  [ "$yes" = 0 ] || return 0
  [ -t 0 ] || fail "run this in a terminal to answer, or pass --yes"
  printf '%s [y/N] ' "$1"
  read -r answer
  case $answer in y | Y | yes | Yes | YES) return 0 ;; esac
  return 1
}

# found NAME PATH: where NAME is, on PATH or else at PATH; prints nothing when it is in neither.
found() {
  command -v "$1" 2> /dev/null && return
  [ -x "$2" ] && echo "$2"
  return 0
}

# at_least A B: whether version A (like 1.27.1) is B or newer.
at_least() {
  awk -v a="$1" -v b="$2" 'BEGIN {
    n = split(a, x, "."); m = split(b, y, ".")
    for (i = 1; i <= (n > m ? n : m); i++) if (x[i] + 0 != y[i] + 0) exit !(x[i] + 0 > y[i] + 0)
  }'
}

tilde() { case $1 in "$HOME"/*) echo "~${1#"$HOME"}" ;; *) echo "$1" ;; esac; }

# The directories to add to PATH, so the installed tools run by name.
path_dirs=
need_on_path() {
  case :$PATH:$path_dirs: in *:"$1":*) ;; *) path_dirs="$path_dirs:$1" ;; esac
}

# sudo_for DIR: "sudo " unless DIR can be written to already.
sudo_for() { [ "$(id -u)" = 0 ] || [ -w "$1" ] || echo "sudo "; }

# The tools to install, as words for the question.
plan=
names=
add_to_plan() {
  plan="$plan $1"
  names="$names|$2"
}

# What is there, and what would be installed.

need_go=$(sed -n 's/^go \([0-9.]*\).*/\1/p' go.mod)
go_bin=$(found go "$GO_ROOT/bin/go")
if [ -n "$go_bin" ]; then
  # Run outside the module, so go.mod doesn't make go switch to another version while it answers.
  have=$(cd / && GOTOOLCHAIN=local "$go_bin" env GOVERSION 2> /dev/null | sed 's/^go//; s/[^0-9.].*//') || true
  toolchain=$(cd / && "$go_bin" env GOTOOLCHAIN 2> /dev/null) || true
  if [ -n "$have" ] && at_least "$have" "$need_go"; then
    go_state="installed: $have at $(tilde "$go_bin")"
  elif [ -n "$have" ] && at_least "$have" 1.21 && [ "$toolchain" != local ]; then
    # Go 1.21 and newer download the version go.mod asks for by themselves.
    go_state="installed: $have at $(tilde "$go_bin"); it downloads Go $need_go by itself when needed"
  else
    go_bin=
  fi
fi
if [ -n "$go_bin" ]; then
  need_on_path "$(dirname "$go_bin")"
else
  go_version=$(curl -fsSL 'https://go.dev/VERSION?m=text' | head -n 1)
  [ -n "$go_version" ] || fail "can't reach go.dev to find the latest Go"
  go_state="install: ${go_version#go}, official build from go.dev, into $GO_ROOT"
  [ ! -e "$GO_ROOT" ] || go_state="$go_state, replacing the old Go there"
  [ -z "$(sudo_for "$(dirname "$GO_ROOT")")" ] || go_state="$go_state (with sudo)"
  add_to_plan go Go
  need_on_path "$GO_ROOT/bin"
fi

cliff_bin=$(found git-cliff "$BIN_DIR/git-cliff")
if [ -n "$cliff_bin" ]; then
  cliff_state="installed at $(tilde "$cliff_bin")"
  need_on_path "$(dirname "$cliff_bin")"
else
  cliff_state="install: $GIT_CLIFF_VERSION, official release, into $(tilde "$BIN_DIR")"
  add_to_plan git-cliff git-cliff
  need_on_path "$BIN_DIR"
fi

goreleaser_bin=$(found goreleaser "$BIN_DIR/goreleaser")
if [ -n "$goreleaser_bin" ]; then
  goreleaser_state="installed at $(tilde "$goreleaser_bin")"
  need_on_path "$(dirname "$goreleaser_bin")"
else
  goreleaser_state="install: $GORELEASER_VERSION, official release, into $(tilde "$BIN_DIR")"
  add_to_plan goreleaser GoReleaser
  need_on_path "$BIN_DIR"
fi

tmux_cmd=
if command -v tmux > /dev/null; then
  tmux_state="installed at $(tilde "$(command -v tmux)")"
else
  s=$(sudo_for /usr)
  if [ "$os" = darwin ]; then
    if command -v brew > /dev/null; then tmux_cmd="brew install tmux"; fi
  elif command -v apt-get > /dev/null; then
    tmux_cmd="${s}apt-get update && ${s}apt-get install -y tmux"
  elif command -v dnf > /dev/null; then
    tmux_cmd="${s}dnf install -y tmux"
  elif command -v pacman > /dev/null; then
    tmux_cmd="${s}pacman -S --needed --noconfirm tmux"
  elif command -v zypper > /dev/null; then
    tmux_cmd="${s}zypper install -y tmux"
  fi
  tmux_state="optional, to try 'pins pane': ${tmux_cmd:-install it with your package manager}"
fi

echo "Tools for working on pins ($os/$arch):"
printf '  %-11s %s\n' Go "$go_state" git-cliff "$cliff_state" GoReleaser "$goreleaser_state" tmux "$tmux_state"
echo

# Installing.

install_go() {
  file=$go_version.$os-$arch.tar.gz
  download "https://dl.google.com/go/$file"
  digest=$(curl -fsSL "https://dl.google.com/go/$file.sha256") || fail "can't download the checksum of $file"
  verify 256 "$tmp/$file" "$digest"
  s=$(sudo_for "$(dirname "$GO_ROOT")")
  # Unpacking over an old Go leaves its stale files behind, so go.dev/doc/install removes it first.
  ${s}rm -rf "$GO_ROOT"
  ${s}mkdir -p "$GO_ROOT"
  ${s}tar -C "$GO_ROOT" --strip-components=1 -xzf "$tmp/$file"
  "$GO_ROOT/bin/go" version > /dev/null || fail "the Go in $GO_ROOT doesn't run"
  echo "Installed Go ${go_version#go} in $GO_ROOT"
}

install_git_cliff() {
  case $os/$arch in
    linux/amd64) target=x86_64-unknown-linux-musl ;;
    linux/arm64) target=aarch64-unknown-linux-musl ;;
    darwin/amd64) target=x86_64-apple-darwin ;;
    darwin/arm64) target=aarch64-apple-darwin ;;
  esac
  file=git-cliff-$GIT_CLIFF_VERSION-$target.tar.gz
  url=https://github.com/orhun/git-cliff/releases/download/v$GIT_CLIFF_VERSION/$file
  download "$url"
  digest=$(curl -fsSL "$url.sha512") || fail "can't download the checksum of $file"
  verify 512 "$tmp/$file" "${digest%% *}"
  tar -C "$tmp" -xzf "$tmp/$file"
  mkdir -p "$BIN_DIR"
  install -m 755 "$tmp/git-cliff-$GIT_CLIFF_VERSION/git-cliff" "$BIN_DIR/git-cliff"
  echo "Installed git-cliff $GIT_CLIFF_VERSION in $(tilde "$BIN_DIR")"
}

install_goreleaser() {
  case $os/$arch in
    linux/amd64) file=goreleaser_Linux_x86_64.tar.gz ;;
    linux/arm64) file=goreleaser_Linux_arm64.tar.gz ;;
    darwin/*) file=goreleaser_Darwin_all.tar.gz ;;
  esac
  base=https://github.com/goreleaser/goreleaser/releases/download/v$GORELEASER_VERSION
  download "$base/$file"
  sums=$(curl -fsSL "$base/checksums.txt") || fail "can't download GoReleaser's checksums"
  verify 256 "$tmp/$file" "$(printf '%s\n' "$sums" | awk -v f="$file" '$2 == f { print $1 }')"
  mkdir -p "$tmp/goreleaser" "$BIN_DIR"
  tar -C "$tmp/goreleaser" -xzf "$tmp/$file"
  install -m 755 "$tmp/goreleaser/goreleaser" "$BIN_DIR/goreleaser"
  echo "Installed GoReleaser $GORELEASER_VERSION in $(tilde "$BIN_DIR")"
}

download() {
  echo "Downloading $1"
  curl -fsSL --output "$tmp/${1##*/}" "$1" || fail "can't download $1"
}

# verify BITS FILE DIGEST: fails unless FILE's SHA-BITS digest is DIGEST.
verify() {
  if command -v "sha${1}sum" > /dev/null; then
    got=$("sha${1}sum" "$2")
  else
    got=$(shasum -a "$1" "$2")
  fi
  [ -n "$3" ] && [ "${got%% *}" = "$3" ] || fail "checksum mismatch for ${2##*/}; nothing was installed from it"
}

if [ -z "$plan" ]; then
  echo "Go, git-cliff and GoReleaser are installed; nothing to do."
else
  # "Go|git-cliff|GoReleaser" reads as "Go, git-cliff and GoReleaser".
  question=$(printf '%s' "${names#|}" | awk -F'|' '{
    s = $1; for (i = 2; i <= NF; i++) s = s (i == NF ? " and " : ", ") $i; print "Install " s "?" }')
  if ! ask "$question"; then
    echo "Nothing installed."
    exit 0
  fi
  for tool in $plan; do
    case $tool in
      go) install_go ;;
      git-cliff) install_git_cliff ;;
      goreleaser) install_goreleaser ;;
    esac
  done
fi

if [ -n "$tmux_cmd" ] && ask "Install tmux too (optional)?"; then
  sh -c "$tmux_cmd"
fi

if [ -n "$path_dirs" ]; then
  echo
  echo "Add this line to your shell profile (~/.profile, ~/.bashrc or ~/.zshrc), then open a new terminal:"
  echo "  export PATH=\"\$PATH$(printf '%s' "$path_dirs" | sed "s|$HOME|\$HOME|g")\""
fi
