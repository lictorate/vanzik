#!/usr/bin/env bash
# bump-version.sh — Update the canonical version string across all files in the repo.
#
# Usage:
#   cd to the root of the repo
#   ./scripts/bump-version.sh <new-version>  (e.g. 0.5.0)
#
# Files updated (only the single canonical version declaration per file —
# historical references like migration names ("v0.4.0 → v0.4.1") and
# back-compat docstrings ("preserves v0.4.0 behavior") are intentionally
# NOT touched):
#   cmd/vanzik/main.go                     — var version = "X.Y.Z"
#   cmd/vanzik-mcp-gateway/main.go         — var version = "X.Y.Z"
#   cmd/vanzik-llm-proxy/main.go           — var version = "X.Y.Z"
#   plugins/python/pyproject.toml              — version = "X.Y.Z" under [project]
#   plugins/python/vanzik/__init__.py      — __version__ = "X.Y.Z"
#   plugins/python/vanzik/adapters/mcp.py  — SDK_VERSION = "X.Y.Z"
#   plugins/typescript/package.json            — "version": "X.Y.Z"
#   plugins/typescript/package-lock.json       — top-level + root-package "version" (rewritten by npm install too)
#   Makefile                                   — VERSION=X.Y.Z
#   docs/SETUP.md                              — "version":"X.Y.Z" (curl example output)
#   docs/API.md                                — "version": "X.Y.Z" (/health response example)
#   docs/MCP_GATEWAY.md                        — "version": "X.Y.Z" (MCP serverInfo example)
#   docs/PROXY_ARCHITECTURE.md                 — "version": "X.Y.Z" (/health response example)
#                                                and `vanzik-mcp-gateway X.Y.Z (` (version example)
#   docs/LLM_API_PROXY.md                      — `vanzik-llm-proxy/X.Y.Z openai-python` (User-Agent example)
#   docs/DEPLOYMENT.md                         — Compose/Kubernetes example image tags
#   docs/CLI.md                                — `vanzik version` example output
#   docs/zh-CN/ copies of the docs above       — the same examples
#
# Portability: uses perl -i -pe for in-place edit. perl is present on macOS
# (BSD) and Linux out of the box, unlike -i with no suffix (GNU sed only).

set -eo pipefail

# Pin a UTF-8 locale so perl reads these files (which contain non-ASCII
# characters) the same way on every platform. check_canonical uses perl, not
# `grep -P`: BSD grep on macOS has no -P, and reading that error as "no
# leftover" would make the final verification a silent false-OK.
export LC_ALL=C.UTF-8

if [ $# -ne 1 ]; then
  echo "Usage: ./scripts/bump-version.sh <new-version>  (e.g. 0.5.0)" >&2
  exit 1
fi

NEW="$1"

# Validate semver format.
if ! [[ "$NEW" =~ ^[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "Error: version must be semver (e.g. 0.5.0), got: $NEW" >&2
  exit 1
fi

# Detect the current version from the canonical source (main.go).
OLD=$(perl -ne 'if (/^\s*version\s*=\s*"([0-9]+\.[0-9]+\.[0-9]+)"/) { print $1; exit }' cmd/vanzik/main.go)

if [ -z "$OLD" ]; then
  echo "Error: could not detect current version from cmd/vanzik/main.go" >&2
  exit 1
fi

if [ "$OLD" = "$NEW" ]; then
  echo "Already at version $NEW — nothing to do."
  exit 0
fi

echo "Bumping $OLD -> $NEW"

# Each entry: "FILE|PERL_REGEX". The regex must:
#   - anchor on the canonical declaration so historical references are safe,
#   - capture the prefix in $1 so we only rewrite the version fragment.
REPLACEMENTS=(
  'cmd/vanzik/main.go|s/(^\s*version\s*=\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'cmd/vanzik-mcp-gateway/main.go|s/(^\s*version\s*=\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'cmd/vanzik-llm-proxy/main.go|s/(^\s*version\s*=\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'plugins/python/pyproject.toml|s/(^version\s*=\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'plugins/python/vanzik/__init__.py|s/(^__version__\s*=\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'plugins/python/vanzik/adapters/mcp.py|s/(^SDK_VERSION\s*=\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'plugins/typescript/package.json|s/(^\s*"version"\s*:\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  # \r? keeps the anchor working on CRLF working trees (Windows core.autocrlf).
  'Makefile|s/(^VERSION=)[0-9]+\.[0-9]+\.[0-9]+(\r?)$/${1}'"$NEW"'${2}/'
  'docs/SETUP.md|s/("version":")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/API.md|s/("version":\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/MCP_GATEWAY.md|s/("version":\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/PROXY_ARCHITECTURE.md|s/("version":\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/PROXY_ARCHITECTURE.md|s/(vanzik-mcp-gateway )[0-9]+\.[0-9]+\.[0-9]+( \()/${1}'"$NEW"'${2}/'
  'docs/LLM_API_PROXY.md|s/(vanzik-llm-proxy\/)[0-9]+\.[0-9]+\.[0-9]+( openai-python)/${1}'"$NEW"'${2}/'
  'docs/DEPLOYMENT.md|s/(image: (?:registry\.example\.com\/|ghcr\.io\/lictorate\/)?vanzik:)[0-9]+\.[0-9]+\.[0-9]+/${1}'"$NEW"'/'
  'docs/CLI.md|s/(^# vanzik )[0-9]+\.[0-9]+\.[0-9]+( \()/${1}'"$NEW"'${2}/'
  # The Chinese copies carry the same examples.
  'docs/zh-CN/SETUP.md|s/("version":")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/zh-CN/API.md|s/("version":\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/zh-CN/MCP_GATEWAY.md|s/("version":\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/zh-CN/PROXY_ARCHITECTURE.md|s/("version":\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/'
  'docs/zh-CN/PROXY_ARCHITECTURE.md|s/(vanzik-mcp-gateway )[0-9]+\.[0-9]+\.[0-9]+( \()/${1}'"$NEW"'${2}/'
  'docs/zh-CN/LLM_API_PROXY.md|s/(vanzik-llm-proxy\/)[0-9]+\.[0-9]+\.[0-9]+( openai-python)/${1}'"$NEW"'${2}/'
  'docs/zh-CN/DEPLOYMENT.md|s/(image: (?:registry\.example\.com\/|ghcr\.io\/lictorate\/)?vanzik:)[0-9]+\.[0-9]+\.[0-9]+/${1}'"$NEW"'/'
  'docs/zh-CN/CLI.md|s/(^# vanzik )[0-9]+\.[0-9]+\.[0-9]+( \()/${1}'"$NEW"'${2}/'
)

for entry in "${REPLACEMENTS[@]}"; do
  FILE="${entry%%|*}"
  EXPR="${entry#*|}"
  if [ ! -f "$FILE" ]; then
    echo "  Warning: $FILE not found, skipping" >&2
    continue
  fi
  perl -i -pe "$EXPR" "$FILE"
  # Confirm the new version now appears in the file.
  if ! grep -Fq "$NEW" "$FILE"; then
    echo "Error: $FILE did not pick up $NEW — check the regex for this file" >&2
    exit 1
  fi
  echo "  Updated $FILE"
done

# package-lock.json has many "version" lines (one per transitive dep). Only
# rewrite occurrences whose previous line is the root package's own
# `"name": "@lictorate/vanzik"` declaration. There are two such occurrences
# (the top-level field and the entry under packages.""). A state variable
# `$g` is set when the previous line names @lictorate/vanzik and consumed by
# the very next "version" line so transitive-dep versions stay untouched.
PLOCK='plugins/typescript/package-lock.json'
if [ -f "$PLOCK" ]; then
  perl -i -pe '
    if ($g) { s/("version"\s*:\s*")[0-9]+\.[0-9]+\.[0-9]+(")/${1}'"$NEW"'${2}/; $g = 0; }
    if (/"name"\s*:\s*"\@lictorate\/vanzik"/) { $g = 1; }
  ' "$PLOCK"
  if ! grep -Fq "\"version\": \"$NEW\"" "$PLOCK"; then
    echo "Error: $PLOCK did not pick up $NEW — check the perl block" >&2
    exit 1
  fi
  echo "  Updated $PLOCK"
fi

echo ""
echo "Done. All files updated to $NEW."
echo ""

# Verify the canonical declaration was rewritten in every targeted file.
# Historical references (e.g. "v0.4.0 → v0.4.1" migration names) are
# expected to remain — those are recorded below for the operator's eye,
# but failing only on residual *canonical* matches keeps the script
# usable for future bumps that span comments/docstrings.
echo "Historical references to $OLD preserved in tracked files:"
TRACKED=(
  cmd/vanzik/main.go
  cmd/vanzik-mcp-gateway/main.go
  cmd/vanzik-llm-proxy/main.go
  plugins/python/pyproject.toml
  plugins/python/vanzik/__init__.py
  plugins/python/vanzik/adapters/mcp.py
  plugins/typescript/package.json
  plugins/typescript/package-lock.json
  Makefile
  docs/SETUP.md
  docs/API.md
  docs/MCP_GATEWAY.md
  docs/PROXY_ARCHITECTURE.md
  docs/LLM_API_PROXY.md
  docs/DEPLOYMENT.md
  docs/CLI.md
  docs/zh-CN/SETUP.md
  docs/zh-CN/API.md
  docs/zh-CN/MCP_GATEWAY.md
  docs/zh-CN/PROXY_ARCHITECTURE.md
  docs/zh-CN/LLM_API_PROXY.md
  docs/zh-CN/DEPLOYMENT.md
  docs/zh-CN/CLI.md
)
grep -Hn "$OLD" "${TRACKED[@]}" 2>/dev/null || echo "  (none)"

# Hard-fail if any *canonical* declaration still carries OLD: these
# regexes mirror the REPLACEMENTS anchors above. A match here means a
# regex above failed silently on a file that was found.
echo ""
echo "Verifying no canonical declaration still references $OLD..."
LEFTOVER=0
check_canonical() {
  local file="$1"
  local pattern="$2"
  [ -f "$file" ] || return 0
  # perl exits 0 on a match, 1 on no match; anything else (a bad regex, an
  # unreadable file) is an error and must not pass as "no leftover".
  local rc=0
  PAT="$pattern" perl -ne 'BEGIN { $p = $ENV{PAT} } if (/$p/) { $hit = 1; last } END { $? ||= ($hit ? 0 : 1) }' "$file" || rc=$?
  case "$rc" in
    0) echo "  FAIL: $file still has canonical declaration matching $pattern" >&2; LEFTOVER=1 ;;
    1) ;;
    *) echo "  FAIL: could not check $file (perl exited $rc)" >&2; LEFTOVER=1 ;;
  esac
}
check_canonical 'cmd/vanzik/main.go'                    "^\s*version\s*=\s*\"$OLD\""
check_canonical 'cmd/vanzik-mcp-gateway/main.go'        "^\s*version\s*=\s*\"$OLD\""
check_canonical 'cmd/vanzik-llm-proxy/main.go'          "^\s*version\s*=\s*\"$OLD\""
check_canonical 'plugins/python/pyproject.toml'             "^version\s*=\s*\"$OLD\""
check_canonical 'plugins/python/vanzik/__init__.py'     "^__version__\s*=\s*\"$OLD\""
check_canonical 'plugins/python/vanzik/adapters/mcp.py' "^SDK_VERSION\s*=\s*\"$OLD\""
check_canonical 'plugins/typescript/package.json'           "^\s*\"version\"\s*:\s*\"$OLD\""
# package-lock.json: only the top-level (line 3) and the root-package entry
# under packages.""; npm emits "version" on the line IMMEDIATELY after the
# matching "name", so the guard is armed for exactly one line. Don't keep it
# armed until the next "name" key: most lockfile entries are keyed by path
# and carry no "name", so any transitive dependency pinned at $OLD
# (fs.realpath@1.0.0, wordwrap@1.0.0) would trip it.
if [ -f 'plugins/typescript/package-lock.json' ]; then
  if perl -ne '
    if ($g && /"version"\s*:\s*"'"$OLD"'"/) { print; exit 1; }
    $g = (/"name"\s*:\s*"\@lictorate\/vanzik"/) ? 1 : 0;
  ' 'plugins/typescript/package-lock.json'; then
    :  # no leftovers
  else
    echo "  FAIL: plugins/typescript/package-lock.json still has a root-package version $OLD" >&2
    LEFTOVER=1
  fi
fi
check_canonical 'Makefile'                                  "^VERSION=$OLD\r?\$"
check_canonical 'docs/SETUP.md'                             "\"version\":\"$OLD\""
check_canonical 'docs/API.md'                               "\"version\":\s*\"$OLD\""
check_canonical 'docs/MCP_GATEWAY.md'                       "\"version\":\s*\"$OLD\""
check_canonical 'docs/PROXY_ARCHITECTURE.md'                "\"version\":\s*\"$OLD\""
check_canonical 'docs/PROXY_ARCHITECTURE.md'                "vanzik-mcp-gateway $OLD \\("
check_canonical 'docs/LLM_API_PROXY.md'                     "vanzik-llm-proxy/$OLD openai-python"
check_canonical 'docs/DEPLOYMENT.md'                        "image: (registry\.example\.com/|ghcr\.io/lictorate/)?vanzik:$OLD"
check_canonical 'docs/CLI.md'                               "^# vanzik $OLD \\("
check_canonical 'docs/zh-CN/SETUP.md'                             "\"version\":\"$OLD\""
check_canonical 'docs/zh-CN/API.md'                               "\"version\":\s*\"$OLD\""
check_canonical 'docs/zh-CN/MCP_GATEWAY.md'                       "\"version\":\s*\"$OLD\""
check_canonical 'docs/zh-CN/PROXY_ARCHITECTURE.md'                "\"version\":\s*\"$OLD\""
check_canonical 'docs/zh-CN/PROXY_ARCHITECTURE.md'                "vanzik-mcp-gateway $OLD \\("
check_canonical 'docs/zh-CN/LLM_API_PROXY.md'                     "vanzik-llm-proxy/$OLD openai-python"
check_canonical 'docs/zh-CN/DEPLOYMENT.md'                        "image: (registry\.example\.com/|ghcr\.io/lictorate/)?vanzik:$OLD"
check_canonical 'docs/zh-CN/CLI.md'                               "^# vanzik $OLD \\("

if [ "$LEFTOVER" -ne 0 ]; then
  echo "Error: at least one canonical declaration still references $OLD — fix the script" >&2
  exit 1
fi
echo "OK — every canonical declaration now references $NEW."

echo ""
echo "Next steps:"
echo "  git diff"
echo "  git commit -am \"Bump version to $NEW\""
echo "  git tag v$NEW"
