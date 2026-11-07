#!/usr/bin/env bash
# Clean-room guard: blocks anything from an employer reaching this public repo.
#
# Usage:
#   scripts/check-clean-room.sh                 pre-commit: identity, go.mod, staged content, gitleaks on staged
#   scripts/check-clean-room.sh --msg FILE      commit-msg: denylist over the commit message
#   scripts/check-clean-room.sh --push          pre-push: reads refs on stdin, scans every pushed commit
#   scripts/check-clean-room.sh --all           manual / before going public: whole tree and whole history
#   scripts/check-clean-room.sh --ci            CI: remotes and go.mod only (the denylist never leaves this machine)
#
# The denylist lives outside the repo on purpose: ~/.config/paytriage/denylist.txt
# (one term per line, case-insensitive, '#' for comments). Never commit it.
# Output names files and commits, never the matched term, so the hook output itself leaks nothing.
# Written for bash 3.2 (macOS default).
set -euo pipefail

cd "$(git rev-parse --show-toplevel)"
mode="${1:-}"
fail=0
err() { echo "clean-room: $*" >&2; fail=1; }
zero='0000000000000000000000000000000000000000'

# ---------- shared checks ----------

check_remotes() {
  local name url
  while read -r name url; do
    [[ -z "${name:-}" ]] && continue
    if [[ ! "$url" =~ github\.com[:/]romanitalian/ ]]; then
      err "remote '$name' points outside github.com/romanitalian: $url"
    fi
  done < <(git remote -v | awk '{print $1, $2}' | sort -u)
}

check_gomod() {
  [[ -f go.mod ]] || return 0
  local allowed mod
  allowed='^(github\.com|golang\.org|google\.golang\.org|gopkg\.in|go\.yaml\.in|go\.opentelemetry\.io|go\.uber\.org|gotest\.tools|honnef\.co|cloud\.google\.com|modernc\.org|mvdan\.cc)/'
  while read -r mod; do
    [[ -z "$mod" ]] && continue
    [[ "$mod" =~ $allowed ]] || err "go.mod: module from a non-allowlisted host: $mod"
  done < <(awk '
    /^(require|tool) \(/ {f=1; next}
    f && /^\)/ {f=0; next}
    f && $1 !~ /^\/\// {print $1}
    /^(require|tool) [^(]/ {print $2}' go.mod)
  if grep -Eq '^replace .*=> *(\.|/)' go.mod \
    || awk '/^replace \(/{f=1;next} f&&/^\)/{f=0} f' go.mod | grep -Eq '=> *(\.|/)'; then
    err "go.mod: replace to a local path is not allowed"
  fi
}

# ---------- denylist ----------

denylist="${PAYTRIAGE_DENYLIST:-$HOME/.config/paytriage/denylist.txt}"
patterns_file=""

load_denylist() {
  if [[ ! -f "$denylist" ]]; then
    err "denylist not found at $denylist (create it by hand; see docs/DESIGN.md §3.1)"
    return 1
  fi
  patterns_file="$(mktemp)"
  trap 'rm -f "$patterns_file"' EXIT
  grep -Ev '^[[:space:]]*(#|$)' "$denylist" | sed 's/[[:space:]]*$//' >"$patterns_file" || true
  if [[ ! -s "$patterns_file" ]]; then
    err "denylist at $denylist is empty"
    return 1
  fi
}

# Does stdin contain any denylisted term?
denied() { grep -qiF -f "$patterns_file"; }

check_identity() {
  local email name
  email="$(git config user.email || true)"
  name="$(git config user.name || true)"
  [[ -z "$email" ]] && err "git user.email is not set for this repo"
  if printf '%s\n%s\n' "$email" "$name" | denied; then
    err "git user.name/user.email contains a denylisted term"
  fi
  return 0
}

# Index content (what will be committed), not the working tree.
check_index_content() {
  local hits
  hits="$(git grep --cached -I -l -i -F -f "$patterns_file" 2>/dev/null || true)"
  [[ -n "$hits" ]] && err "denylisted term in staged files: $(echo "$hits" | tr '\n' ' ')"
  if git ls-files --cached | denied; then
    err "denylisted term in a file path"
  fi
  return 0
}

# Every commit in the rev-list args: patch, message, author and committer.
check_commits() {
  local c bad=""
  for c in $(git rev-list "$@"); do
    if git show --format='%an %ae %cn %ce%n%B' --patch "$c" 2>/dev/null | denied; then
      bad="$bad ${c:0:10}"
    fi
  done
  [[ -n "$bad" ]] && err "denylisted term in commits:$bad"
  return 0
}

need_gitleaks() {
  command -v gitleaks >/dev/null && return 0
  err "gitleaks not installed (brew install gitleaks)"
  return 1
}

# ---------- modes ----------

case "$mode" in
  --ci)
    check_remotes
    check_gomod
    ;;

  --msg)
    msgfile="${2:?--msg needs the commit message file}"
    if load_denylist; then
      if grep -v '^#' "$msgfile" | denied; then err "denylisted term in the commit message"; fi
    fi
    ;;

  --push)
    check_remotes
    check_gomod
    have_deny=0; load_denylist && have_deny=1 && check_identity
    have_leaks=0; need_gitleaks && have_leaks=1
    # stdin: <local ref> <local sha> <remote ref> <remote sha>
    while read -r _lref lsha _rref rsha; do
      [[ -z "${lsha:-}" || "$lsha" == "$zero" ]] && continue   # empty line or branch deletion
      if [[ "$rsha" == "$zero" ]]; then
        revs=("$lsha" --not --remotes)                         # new branch: all commits the remote lacks
        range="$lsha"
      else
        revs=("$rsha..$lsha")
        range="$rsha..$lsha"
      fi
      [[ $have_deny -eq 1 ]] && check_commits "${revs[@]}"
      if [[ $have_leaks -eq 1 ]]; then
        gitleaks git --no-banner --redact --log-opts="$range" >/dev/null 2>&1 \
          || err "gitleaks found a possible secret in pushed commits"
      fi
    done
    ;;

  --all)
    check_remotes
    check_gomod
    if load_denylist; then
      check_identity
      check_index_content
      if git rev-parse -q --verify HEAD >/dev/null; then check_commits --all; fi
    fi
    if need_gitleaks; then
      if git rev-parse -q --verify HEAD >/dev/null; then
        gitleaks git --no-banner --redact >/dev/null 2>&1 || err "gitleaks found a possible secret in history"
      fi
      gitleaks dir --no-banner --redact . >/dev/null 2>&1 || err "gitleaks found a possible secret in the tree"
    fi
    ;;

  "")
    check_remotes
    check_gomod
    if load_denylist; then
      check_identity
      check_index_content
    fi
    if need_gitleaks; then
      gitleaks git --pre-commit --staged --no-banner --redact >/dev/null 2>&1 \
        || err "gitleaks found a possible secret in staged changes"
    fi
    ;;

  *)
    echo "usage: $0 [--msg FILE | --push | --all | --ci]" >&2
    exit 2
    ;;
esac

if [[ $fail -ne 0 ]]; then
  echo "clean-room: FAILED" >&2
  exit 1
fi
echo "clean-room: ok"
