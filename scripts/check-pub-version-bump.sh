#!/usr/bin/env bash
# Fails when a Dart package of this repository has changed under lib/ since its version line in pubspec.yaml was last changed.
#
# pub.dev refuses a second upload of a version, and .github/workflows/publish-pub-dev.yml skips a package whose version is already published.
# So a package whose lib/ changed without a version bump is skipped on every release and its fixes never reach users (flutter_probe_annotation
# and flutter_probe_gen sat at 0.9.9 for months this way). Run it before a release tag; the publish workflow runs it before it skips.
#
# It judges the committed state (HEAD), not uncommitted edits.
#
# Usage: scripts/check-pub-version-bump.sh [REPO_ROOT] [PACKAGE_DIR...]
# Defaults: the repository of this script, and the two packages that have their own version line: probe_annotation and probe_gen.
# The repository needs its full history (a shallow clone cannot tell when the version line changed, and the script says so).
set -euo pipefail

root="${1:-$(cd "$(dirname "$0")/.." && pwd)}"
shift || true
if [ "$#" -eq 0 ]; then
  set -- probe_annotation probe_gen
fi

git -C "$root" rev-parse --git-dir >/dev/null 2>&1 || { echo "check-pub-version-bump: $root is not a git repository" >&2; exit 2; }
if [ "$(git -C "$root" rev-parse --is-shallow-repository)" = "true" ]; then
  echo "check-pub-version-bump: $root is a shallow clone; fetch the full history (fetch-depth: 0) so the last version change can be found" >&2
  exit 2
fi

status=0
for pkg in "$@"; do
  pubspec="$pkg/pubspec.yaml"
  version="$(git -C "$root" show "HEAD:$pubspec" 2>/dev/null | sed -n 's/^version: *//p' | head -1)"
  if [ -z "$version" ]; then
    echo "check-pub-version-bump: no version line in $pubspec" >&2
    status=2
    continue
  fi
  # The newest commit that added or removed a line starting with "version:" in the pubspec.
  bump="$(git -C "$root" log -1 --format=%H -G '^version:' -- "$pubspec")"
  if [ -z "$bump" ]; then
    echo "check-pub-version-bump: the version line of $pubspec was never committed" >&2
    status=2
    continue
  fi
  changed="$(git -C "$root" diff --name-only "$bump" HEAD -- "$pkg/lib")"
  if [ -n "$changed" ]; then
    count="$(printf '%s\n' "$changed" | wc -l | tr -d ' ')"
    echo "FAIL $pkg: version $version was set in $(git -C "$root" log -1 --format='%h %s' "$bump"), and $count file(s) under $pkg/lib/ changed after it:" >&2
    printf '%s\n' "$changed" | sed 's/^/  /' >&2
    echo "  Bump the version in $pubspec (and its CHANGELOG), or pub.dev keeps serving $version without these changes." >&2
    status=1
  else
    echo "ok   $pkg $version: no change under $pkg/lib/ since the version was set"
  fi
done
exit "$status"
