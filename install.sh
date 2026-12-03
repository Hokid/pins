#!/bin/sh
# Installs pins, or updates it, from the binaries published with its GitHub releases:
#
#   curl -fsSL https://raw.githubusercontent.com/Hokid/pins/main/install.sh | sh
#
# PINS_INSTALL_DIR  the folder to put pins in; ~/.local/bin by default
# PINS_VERSION      the release to install, like v0.6.0; the latest by default
set -eu

repo=https://github.com/Hokid/pins

fail() {
  echo "install.sh: $*" >&2
  exit 1
}

tilde() { case $1 in "$HOME"/*) echo "~${1#"$HOME"}" ;; *) echo "$1" ;; esac; }

latest() {
  url=$(curl -fsSIL --output /dev/null --write-out '%{url_effective}' "$repo/releases/latest") ||
    fail "can't reach GitHub to find the latest release of pins"
  # GitHub redirects to the latest release's page, or to the list of releases when there is none.
  case $url in
    */releases/tag/v*) echo "${url##*/}" ;;
    *) fail "pins has no release yet; install it with Go instead: go install github.com/hokid/pins/cmd/pins@latest" ;;
  esac
}

# terminal: whether someone is there to answer. Questions go to the terminal, since stdin carries this script.
terminal() { (: < /dev/tty) 2> /dev/null; }

# ask QUESTION: true for yes.
ask() {
  printf '%s [y/N] ' "$1"
  read -r answer < /dev/tty || return 1
  case $answer in y | Y | yes | Yes | YES) return 0 ;; esac
  return 1
}

# profile: the startup file of the user's shell, where a PATH line goes.
profile() {
  case ${SHELL##*/} in
    zsh) echo "${ZDOTDIR:-$HOME}/.zshrc" ;;
    # Terminals on macOS start bash as a login shell, which reads ~/.bash_profile and not ~/.bashrc.
    bash) if [ "$os" = darwin ]; then echo "$HOME/.bash_profile"; else echo "$HOME/.bashrc"; fi ;;
    fish) echo "${XDG_CONFIG_HOME:-$HOME/.config}/fish/config.fish" ;;
    *) echo "$HOME/.profile" ;;
  esac
}

sha256() {
  if command -v sha256sum > /dev/null; then
    sha256sum "$1"
  elif command -v shasum > /dev/null; then
    shasum -a 256 "$1"
  else
    fail "sha256sum or shasum is needed to check the download"
  fi
}

main() {
  dir=${PINS_INSTALL_DIR:-$HOME/.local/bin}
  case $(uname -s) in
    Linux) os=linux ;;
    Darwin) os=darwin ;;
    *) fail "pins runs on Linux and macOS only" ;;
  esac
  case $(uname -m) in
    x86_64 | amd64) arch=amd64 ;;
    aarch64 | arm64) arch=arm64 ;;
    *) fail "pins has no build for this CPU: $(uname -m)" ;;
  esac
  for tool in curl tar; do
    command -v "$tool" > /dev/null || fail "$tool is needed to download pins; install it first"
  done

  if [ -n "${PINS_VERSION:-}" ]; then
    version=v${PINS_VERSION#v}
    printf '%s\n' "$version" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+$' ||
      fail "PINS_VERSION should be a release like v0.6.0, not $PINS_VERSION"
  else
    version=$(latest)
  fi

  dest=$dir/pins
  old=
  if [ -x "$dest" ]; then
    old=$("$dest" version 2> /dev/null | awk '{ print $2 }') || true
  fi

  if [ "$old" = "$version" ]; then
    echo "pins $version is already installed in $(tilde "$dir")."
  else
    tmp=$(mktemp -d)
    trap 'rm -rf "$tmp"' EXIT
    # The names .goreleaser.yaml gives the release's files.
    file=pins_${version#v}_${os}_$arch.tar.gz
    sums=pins_${version#v}_checksums.txt
    base=$repo/releases/download/$version
    echo "Downloading pins $version for $os/$arch"
    curl -fsSL --output "$tmp/$file" "$base/$file" ||
      fail "can't download $base/$file; the releases are at $repo/releases"
    curl -fsSL --output "$tmp/$sums" "$base/$sums" || fail "can't download $base/$sums"
    want=$(awk -v f="$file" '$2 == f { print $1 }' "$tmp/$sums")
    got=$(sha256 "$tmp/$file")
    [ -n "$want" ] && [ "${got%% *}" = "$want" ] || fail "$file doesn't match its checksum; nothing was installed"
    tar -xzf "$tmp/$file" -C "$tmp" pins
    "$tmp/pins" version > /dev/null || fail "the downloaded pins doesn't run on this machine; nothing was installed"
    mkdir -p "$dir"
    # A copy in the same folder, then renamed over the old one: a pins that is running keeps its file.
    cp "$tmp/pins" "$dir/.pins.new"
    chmod 755 "$dir/.pins.new"
    mv -f "$dir/.pins.new" "$dest"
    if [ -n "$old" ]; then
      echo "Updated pins from $old to $version in $(tilde "$dir")."
    else
      echo "Installed pins $version in $(tilde "$dir")."
    fi
  fi

  found=$(command -v pins || true)
  if [ -z "$found" ]; then
    rc=$(profile)
    case $dir in "$HOME"/*) path_dir="\$HOME${dir#"$HOME"}" ;; *) path_dir=$dir ;; esac
    case $rc in
      *.fish) line="fish_add_path \"$path_dir\"" ;;
      *) line="export PATH=\"$path_dir:\$PATH\"" ;;
    esac
    echo
    if [ -f "$rc" ] && grep -qxF "$line" "$rc"; then
      echo "$(tilde "$rc") already adds $(tilde "$dir") to your PATH. Open a new terminal to run pins by name."
    else
      echo "$(tilde "$dir") isn't on your PATH. This line in $(tilde "$rc") adds it:"
      echo "  $line"
      if terminal && ask "Add it to $(tilde "$rc")?"; then
        mkdir -p "$(dirname "$rc")"
        printf '\n# Added by the pins install script\n%s\n' "$line" >> "$rc"
        echo "Added. Open a new terminal to run pins by name."
      else
        echo "Add it yourself, then open a new terminal to run pins by name."
      fi
    fi
  elif [ "$found" != "$dest" ]; then
    echo
    echo "Another pins comes first on your PATH: $(tilde "$found")."
    echo "Remove it, or put $(tilde "$dir") before $(tilde "$(dirname "$found")") on your PATH."
  fi

  if [ -z "$old" ]; then
    echo
    echo "Next, set pins up for your agent (claude, codex or gemini): pins install --agent <agent>"
  elif [ "$old" != "$version" ]; then
    echo
    if terminal; then
      # pins update lists what it would change in the agent setups and asks before changing anything.
      echo "Checking your agent setups (pins update):"
      "$dest" update < /dev/tty
    else
      echo "Next, bring your agent setups up to date: pins update"
    fi
  fi
}

# Everything runs from here, on the last line, so a download of this script cut short runs nothing.
main
