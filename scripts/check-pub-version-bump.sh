#!/usr/bin/env bash
# Fails when the contents of a Dart package of this repository changed since the version of its pubspec.yaml was set.
#
# pub.dev refuses a second upload of a version, and .github/workflows/publish-pub-dev.yml skips a package whose version is already published.
# So a package whose contents changed without a version bump is skipped on every release and the change never reaches users
# (flutter_probe_annotation and flutter_probe_gen sat at 0.9.9 for months this way).
#
# The baseline is the first commit, on the first-parent history of the pubspec, whose version VALUE is the current one. A change of
# spacing, a comment or the position of the line is not a bump and does not move it. A value that changed and changed back (0.10.0, 0.10.1,
# 0.10.0) has the commit of its first appearance as the baseline: pub.dev may hold 0.10.0 with the contents of that time, so a later return to
# the value is not a new version. The rule assumes the package changes reach main by squash merge, one commit per pull request, and walks the
# first-parent history for that reason. A merge commit (`git merge --no-ff`) of a side branch that holds a bump and then a later edit is ONE commit
# on that walk: it is the baseline, the edit in it counts as part of the bump, and the check prints ok. That is right for an unpublished version (the
# bump and the edit ship together), but the check cannot see the bump commit inside the merge, so do not merge a package change that way.
#
# More than lib/ ships: probe_gen/build.yaml is the builder definition, and the pubspec's dependency ranges, environment and description are what a
# consumer resolves. So everything in the package directory counts since the baseline, the whole pubspec.yaml included (a changed version LINE with
# the same value is a pubspec change like any other), except what cannot change what the package does or needs:
#   - CHANGELOG.md and README.md (documentation; they ship with the next version);
#   - test/ (not used by a consumer).
# Any other file, new or changed or deleted, needs a bump. The package has no example/ directory; if one is added it counts, since pub publishes
# it. The list is the git history of the package directory, not the output of `dart pub publish`, which needs the network for some of its
# checks; the packages have no .pubignore. Comparing with the archive that pub.dev holds is a possible follow-up, not done here.
#
# The version line must be exactly `version: X.Y.Z`, with an optional pre-release (`-next.1`) and build (`+3`) suffix as semver and pub allow,
# and there must be exactly one line that starts with `version:` in column 0. Anything else is an error (exit 2), so that no edit of the line
# can hide a change.
#
# Run it before a release tag; the publish workflow, which runs it before it skips a package, is the authority. It judges the committed state
# (HEAD, and says which commit), not uncommitted edits.
#
# Usage: scripts/check-pub-version-bump.sh [REPO_ROOT] [PACKAGE_DIR...]
# Defaults: the repository of this script, and the two packages that have their own version line: probe_annotation and probe_gen.
# The repository needs its full history (a shallow clone cannot tell when the version was set, and the script says so).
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

# The version value of a pubspec text on stdin: the first line that starts with "version:" in column 0, without the spaces around the value and without a
# trailing comment. Empty when there is none. Used for history, where a line may be in any shape; HEAD is checked strictly below.
version_value() { grep -m1 '^version:' | sed -e 's/^version:[[:space:]]*//' -e 's/[[:space:]]*#.*$//' -e 's/[[:space:]]*$//' || true; }

semver='^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$'

head_sha="$(git -C "$root" rev-parse HEAD)"
echo "check-pub-version-bump: judging $(git -C "$root" rev-parse --abbrev-ref HEAD) at $(git -C "$root" log -1 --format='%h %s' HEAD)"

status=0
for pkg in "$@"; do
  # A package is a directory of the repository, written without a trailing slash and present at HEAD: anything else would otherwise be reported as a
  # missing version line, which says nothing about the real mistake.
  case "$pkg" in
    */)
      echo "check-pub-version-bump: the package argument \"$pkg\" ends with a slash; write the directory without it (for example ${pkg%/})" >&2
      status=2
      continue
      ;;
  esac
  if [ -z "$pkg" ] || ! git -C "$root" cat-file -e "HEAD:$pkg" 2>/dev/null; then
    echo "check-pub-version-bump: \"$pkg\" is not a directory of this repository at HEAD (the packages are probe_annotation and probe_gen)" >&2
    status=2
    continue
  fi
  pubspec="$pkg/pubspec.yaml"
  text="$(git -C "$root" show "HEAD:$pubspec" 2>/dev/null || true)"
  lines="$(printf '%s\n' "$text" | grep -c '^version:' || true)"
  if [ "$lines" = "0" ]; then
    echo "check-pub-version-bump: no version line in $pubspec" >&2
    status=2
    continue
  fi
  if [ "$lines" != "1" ]; then
    echo "check-pub-version-bump: $pubspec has $lines lines that start with \"version:\" in column 0; it must have exactly one" >&2
    status=2
    continue
  fi
  line="$(printf '%s\n' "$text" | grep '^version:')"
  if ! printf '%s\n' "$line" | grep -Eq "^version: ${semver#^}"; then
    echo "check-pub-version-bump: the version line of $pubspec is \"$line\"; it must be exactly \"version: X.Y.Z\" (a -pre-release and a +build suffix are allowed), with one space and no comment" >&2
    status=2
    continue
  fi
  version="${line#version: }"

  # The baseline: the oldest commit, on the first-parent history of the pubspec, whose version value is the current one.
  bump=""
  for c in $(git -C "$root" log --first-parent --reverse --format=%H -- "$pubspec"); do
    v="$(git -C "$root" show "$c:$pubspec" 2>/dev/null | version_value)"
    if [ "$v" = "$version" ]; then
      bump="$c"
      break
    fi
  done
  if [ -z "$bump" ]; then
    echo "check-pub-version-bump: no commit on the first-parent history of $pubspec has the version $version" >&2
    status=2
    continue
  fi

  # Files of the package changed since then, without the exclusions. The whole pubspec counts, the version line too.
  # A failure of git diff is an error (exit 2), not "nothing changed": only the filter below may find nothing.
  if ! diffed="$(git -C "$root" diff --no-renames --name-only "$bump" "$head_sha" -- "$pkg")"; then
    echo "check-pub-version-bump: git diff $bump $head_sha failed for $pkg, so the package cannot be judged" >&2
    status=2
    continue
  fi
  changed="$(printf '%s\n' "$diffed" | grep -v -x -e '' -e "$pkg/CHANGELOG.md" -e "$pkg/README.md" | grep -v "^$pkg/test/" || true)"
  if [ -n "$changed" ]; then
    count="$(printf '%s\n' "$changed" | wc -l | tr -d ' ')"
    echo "FAIL $pkg: version $version was first set in $(git -C "$root" log -1 --format='%h %s' "$bump"), and $count part(s) of the package contents changed after it:" >&2
    printf '%s\n' "$changed" | sed 's/^/  /' >&2
    echo "  Bump the version in $pubspec (and its CHANGELOG), or pub.dev keeps serving $version without these changes." >&2
    status=1
  else
    echo "ok   $pkg $version: the package contents have not changed since the version was first set"
  fi
done
exit "$status"
