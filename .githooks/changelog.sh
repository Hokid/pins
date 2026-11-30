#!/bin/sh
# Writes CHANGELOG.md entries from the messages of commits that land on main.
# The post-commit and post-merge hooks call it; `changelog.sh add <commit>...` catches up by hand.
set -eu

branch=main
file=CHANGELOG.md
header='# Changelog

Every commit that lands on `main` adds an entry here, made from its commit message by
`.githooks/changelog.sh`; a commit that changes only files the release leaves out adds none. Newest first.
'

# Puts file $E first under the "## $D" heading, keeping the date headings newest first.
insert_awk='
function put(  l) { while ((getline l < ENVIRON["E"]) > 0) print l; close(ENVIRON["E"]) }
eat && $0 == "" { eat = 0; next }
{ eat = 0 }
!done && /^## [0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]$/ && $2 <= ENVIRON["D"] {
  done = 1
  if ($2 == ENVIRON["D"]) { print; print ""; put(); print ""; eat = 1; next }
  print "## " ENVIRON["D"]; print ""; put(); print ""
}
{ print; last = $0 }
END { if (!done) { if (last != "") print ""; print "## " ENVIRON["D"]; print ""; put() } }
'

# Swaps the entry equal to file $O for file $N; exits 1 when there is none.
swap_awk='
function slurp(f,  l, s) { while ((getline l < f) > 0) s = s l "\n"; close(f); return s }
function flush(  b) {
  b = blk; sub(/\n+$/, "\n", b)
  if (!done && b == old) { printf "%s%s", new, substr(blk, length(b) + 1); done = 1 }
  else printf "%s", blk
  blk = ""; inblk = 0
}
BEGIN { old = slurp(ENVIRON["O"]); new = slurp(ENVIRON["N"]) }
/^##/ { if (inblk) flush(); if (/^### /) { inblk = 1; blk = $0 "\n"; next } }
inblk { blk = blk $0 "\n"; next }
{ print }
END { if (inblk) flush(); exit !done }
'

cd "$(git rev-parse --show-toplevel)"
# post-commit can inherit the index path of the commit that just finished.
unset GIT_INDEX_FILE
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

say() { printf 'changelog: %s\n' "$*" >&2; }

on_branch() { [ "$(git symbolic-ref --quiet --short HEAD)" = "$branch" ]; }

# A commit that edits the changelog itself carries its own entry.
logs_itself() { [ -n "$(git diff-tree --no-commit-id --name-only -r --root "$1" -- "$file")" ]; }

# A commit that changes only files left out of the release archive (export-ignore) isn't part of what ships.
unreleased() {
  files=$(git diff-tree --no-commit-id --name-only -r --root "$1")
  [ -n "$files" ] && ! printf '%s\n' "$files" | git check-attr --stdin export-ignore | grep -qv ': export-ignore: set$'
}

unlogged() { for c in $(git rev-list --reverse --no-merges "$1"); do logs_itself "$c" || unreleased "$c" || echo "$c"; done; }

# Only a changelog identical to HEAD's is rewritten, so uncommitted edits are neither lost nor committed.
changelog_clean() {
  git diff --quiet HEAD -- "$file" && git diff --cached --quiet -- "$file" &&
    { git cat-file -e "HEAD:$file" 2>/dev/null || [ ! -e "$file" ]; }
}

# "### <subject>", then the body without its trailer block.
entry() {
  printf '### %s\n' "$(git show -s --format=%s "$1")"
  body=$(git show -s --format=%b "$1")
  trailers=$(git show -s --format='%(trailers:only)' "$1")
  if [ -n "$trailers" ] && [ "$(printf '%s\n' "$body" | awk -v RS= '{ p = $0 } END { print p }')" = "$trailers" ]; then
    body=$(printf '%s\n' "$body" | awk -v RS= -v ORS='\n\n' '{ p[NR] = $0 } END { for (i = 1; i < NR; i++) print p[i] }')
  fi
  [ -z "$body" ] || printf '\n%s\n' "$body"
}

# add_entries DATE COMMIT... (oldest first, so the newest ends up on top)
add_entries() {
  d=$1; shift
  for c; do
    entry "$c" > "$tmp/entry"
    { cat "$file" 2>/dev/null || printf '%s' "$header"; } | D=$d E="$tmp/entry" awk "$insert_awk" > "$tmp/out"
    cat "$tmp/out" > "$file"
  done
}

# Plumbing rather than `git commit`: it works while MERGE_HEAD still exists (post-merge), runs no hooks
# and leaves whatever else is staged out of the commit.
changelog_tree() {
  GIT_INDEX_FILE="$tmp/index" git read-tree HEAD
  GIT_INDEX_FILE="$tmp/index" git update-index --add -- "$file"
  GIT_INDEX_FILE="$tmp/index" git write-tree
}

move_head() {
  git update-ref -m "changelog: $2" HEAD "$1" "$(git rev-parse HEAD)"
  git update-index --add -- "$file"
}

amend_head() {
  tree=$(changelog_tree)
  parents=$(git show -s --format=%P HEAD | sed 's/[^ ][^ ]*/-p &/g')
  new=$(git cat-file commit HEAD | sed '1,/^$/d' |
    GIT_AUTHOR_NAME=$(git show -s --format=%an HEAD) GIT_AUTHOR_EMAIL=$(git show -s --format=%ae HEAD) \
    GIT_AUTHOR_DATE=$(git show -s --format=%ad --date=raw HEAD) git commit-tree "$tree" $parents)
  move_head "$new" 'amend'
}

commit_on_head() {
  new=$(printf '%s\n' "$1" | git commit-tree "$(changelog_tree)" -p HEAD)
  move_head "$new" "$1"
}

# After `git commit --amend` on a commit whose entry the hook wrote: rewrite the entry from the new message.
refresh_entry() {
  [ "$(git rev-parse -q --verify "HEAD:$file")" = "$(git rev-parse -q --verify "$1:$file")" ] || return 0
  entry "$1" > "$tmp/old"
  entry HEAD > "$tmp/new"
  ! cmp -s "$tmp/old" "$tmp/new" || return 0
  O="$tmp/old" N="$tmp/new" awk "$swap_awk" "$file" > "$tmp/out" || return 0
  cat "$tmp/out" > "$file"
  amend_head
  say "rewrote the entry in $file; the commit is now $(git rev-parse --short HEAD)"
}

post_commit() {
  on_branch || return 0
  # A multi-commit cherry-pick or revert keeps its own copy of the index, so moving HEAD under it breaks the next pick.
  if [ -d "$(git rev-parse --git-path sequencer)" ]; then
    say "no entry during a cherry-pick/revert sequence; when it finishes: .githooks/changelog.sh add $(git rev-parse --short HEAD)"
    return 0
  fi
  if ! changelog_clean; then
    say "$file has uncommitted changes, so $(git rev-parse --short HEAD) got no entry; add it with: .githooks/changelog.sh add HEAD"
    return 0
  fi
  amend=
  case $(git reflog -1 --format=%gs) in 'commit (amend):'*) amend=1 ;; esac
  if git rev-parse -q --verify 'HEAD^2' > /dev/null; then
    # A merge committed after resolving conflicts: log the merged commits, not the merge.
    [ -z "$amend" ] || return 0
    set -- $(unlogged 'HEAD^1..HEAD')
  elif logs_itself HEAD; then
    if [ -n "$amend" ]; then refresh_entry "$(git rev-parse 'HEAD@{1}')"; fi
    return 0
  elif unreleased HEAD; then
    return 0
  else
    set -- "$(git rev-parse HEAD)"
  fi
  [ $# -gt 0 ] || return 0
  add_entries "$(date +%F)" "$@"
  amend_head
  say "added $# entry(ies) to $file; the commit is now $(git rev-parse --short HEAD)"
}

post_merge() {
  [ "$1" = 0 ] && on_branch || return 0
  orig=$(git rev-parse -q --verify ORIG_HEAD) || return 0
  set -- $(unlogged "$orig..HEAD")
  [ $# -gt 0 ] || return 0
  if ! changelog_clean; then
    say "$file has uncommitted changes, so the merged commits got no entries; add them with: .githooks/changelog.sh add $*"
    return 0
  fi
  add_entries "$(date +%F)" "$@"
  if [ "$(git rev-parse -q --verify 'HEAD^2')" ] && [ "$(git rev-parse 'HEAD^1')" = "$orig" ]; then
    amend_head
    say "added $# entry(ies) to $file; the merge commit is now $(git rev-parse --short HEAD)"
  else
    # A fast-forward has no commit of its own to amend.
    commit_on_head 'Update changelog'
    say "added $# entry(ies) to $file in a new commit $(git rev-parse --short HEAD)"
  fi
}

case ${1:-} in
  post-commit) post_commit ;;
  post-merge) post_merge "${2:-0}" ;;
  add)
    shift
    for c; do add_entries "$(git show -s --format=%cs "$c")" "$(git rev-parse --verify "$c^{commit}")"; done
    ;;
  *) echo "usage: .githooks/changelog.sh add <commit>..." >&2; exit 2 ;;
esac
