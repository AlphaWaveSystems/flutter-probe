#!/usr/bin/env bash
# Fails when the contents of a Dart package of this repository changed since the version line in its pubspec.yaml was last changed.
#
# pub.dev refuses a second upload of a version, and .github/workflows/publish-pub-dev.yml skips a package whose version is already published.
# So a package whose contents changed without a version bump is skipped on every release and the change never reaches users
# (flutter_probe_annotation and flutter_probe_gen sat at 0.9.9 for months this way). More than lib/ ships: probe_gen/build.yaml is the builder
# definition, and the pubspec's dependency ranges, environment and description are what a consumer resolves. So everything in the package directory
# counts, except what cannot change what the package does or needs:
#   - the version line of pubspec.yaml itself (a bump moves the point the check measures from);
#   - CHANGELOG.md and README.md (documentation; they ship with the next version);
#   - test/ (not used by a consumer).
# Any other file, new or changed or deleted, and any other line of pubspec.yaml, needs a bump. The package has no example/ directory; if one is added it
# counts, since pub publishes it. The list is the git history of the package directory, not the output of `dart pub publish`, which needs the network
# for some of its checks; the packages have no .pubignore.
#
# Run it before a release tag; the publish workflow runs it before it skips a package. It judges the committed state (HEAD), not uncommitted edits.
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
  # Files of the package changed since then, without the three exclusions. The pubspec is judged apart, below.
  changed="$(git -C "$root" diff --no-renames --name-only "$bump" HEAD -- "$pkg" \
    | grep -v -x -e "$pubspec" -e "$pkg/CHANGELOG.md" -e "$pkg/README.md" | grep -v "^$pkg/test/" || true)"
  # The pubspec counts when anything but the version line differs.
  before="$(git -C "$root" show "$bump:$pubspec" | grep -v '^version:' || true)"
  after="$(git -C "$root" show "HEAD:$pubspec" | grep -v '^version:' || true)"
  if [ "$before" != "$after" ]; then
    changed="$(printf '%s\n%s\n' "$pubspec (a line other than version:)" "$changed" | sed '/^$/d')"
  fi
  if [ -n "$changed" ]; then
    count="$(printf '%s\n' "$changed" | wc -l | tr -d ' ')"
    echo "FAIL $pkg: version $version was set in $(git -C "$root" log -1 --format='%h %s' "$bump"), and $count part(s) of the package contents changed after it:" >&2
    printf '%s\n' "$changed" | sed 's/^/  /' >&2
    echo "  Bump the version in $pubspec (and its CHANGELOG), or pub.dev keeps serving $version without these changes." >&2
    status=1
  else
    echo "ok   $pkg $version: the package contents have not changed since the version was set"
  fi
done
exit "$status"
