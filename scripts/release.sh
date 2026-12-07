#!/usr/bin/env bash
set -euo pipefail

# Release script for FlutterProbe
# Usage: ./scripts/release.sh <version>
# Example: ./scripts/release.sh 0.2.0

VERSION="${1:-}"

if [ -z "$VERSION" ]; then
  echo "Usage: $0 <version>"
  echo "Example: $0 0.2.0"
  exit 1
fi

# Validate semver format: X.Y.Z (stable) or X.Y.Z-next.N (canary, see
# docs/ops/release-pipeline.md). A canary tag runs release-canary.yml only.
if ! echo "$VERSION" | grep -qE '^[0-9]+\.[0-9]+\.[0-9]+(-next\.[0-9]+)?$'; then
  echo "Error: version must be X.Y.Z or X.Y.Z-next.N (e.g., 0.2.0 or 0.2.0-next.1)"
  exit 1
fi

REPO_ROOT="$(cd "$(dirname "$0")/.." && pwd)"
cd "$REPO_ROOT"

# Check for uncommitted changes
if ! git diff --quiet || ! git diff --cached --quiet; then
  echo "Error: working tree has uncommitted changes. Please commit or stash first."
  exit 1
fi

# Check tag doesn't already exist
if git rev-parse "v$VERSION" >/dev/null 2>&1; then
  echo "Error: tag v$VERSION already exists."
  exit 1
fi

# The publish workflow has jobs for flutter_probe_annotation and flutter_probe_gen as well (how a publish is accepted is open, see
# docs/ops/release-pipeline.md), but pub.dev refuses a version it already has and the workflow skips it, so a package whose contents changed without a version bump would silently stay at the old code. Stop here instead.
if [[ "$VERSION" != *-next.* ]]; then
  # The tree is clean (checked above); the check judges the commit HEAD points at and prints it. Say so when that is not main's head: the
  # publish workflow, which runs the same check on the tag, is the authority.
  if git rev-parse --verify -q origin/main >/dev/null && ! git merge-base --is-ancestor origin/main HEAD; then
    echo "Note: HEAD ($(git rev-parse --short HEAD)) does not contain origin/main ($(git rev-parse --short origin/main)); the check judges HEAD only."
  fi
  if ! "$REPO_ROOT/scripts/check-pub-version-bump.sh" "$REPO_ROOT"; then
    echo "Error: bump the version of the package(s) above first (docs/ops/release-pipeline.md, the release PR checklist)."
    exit 1
  fi
fi

echo "Releasing FlutterProbe v$VERSION..."

# Update VERSION file
echo "$VERSION" > VERSION

# Update probe_agent/pubspec.yaml version field
sed -i '' "s/^version: .*/version: $VERSION/" probe_agent/pubspec.yaml

# Update vscode/package.json version field
sed -i '' "s/\"version\": \".*\"/\"version\": \"$VERSION\"/" vscode/package.json

echo "  Updated VERSION"
echo "  Updated probe_agent/pubspec.yaml"
echo "  Updated vscode/package.json"

# No commit and no tag here. The release PR is merged first, and the tag goes on its merge commit: a squash merge makes a new
# commit on main, so a tag made on this branch would point at a commit that is not on main.
echo ""
echo "The three version files above are bumped. Finish the release by hand (docs/ops/release-pipeline.md, the release PR checklist):"
echo "  1. Bump the other version files and move CHANGELOG Unreleased into [$VERSION]."
echo "  2. Open the release PR and merge it to main through review."
echo "  3. Tag the merge commit on main and push only the tag:"
echo "       git tag v$VERSION <merge-commit-sha>"
echo "       git push origin v$VERSION"
