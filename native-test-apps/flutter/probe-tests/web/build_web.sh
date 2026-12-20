#!/bin/sh
# Builds the fixture for the web, one build per suite file (each file needs its own screen, chosen at compile time).
#   FLUTTER=/path/to/flutter sh probe-tests/web/build_web.sh <default|list|selection|textinput>   (from native-test-apps/flutter)
# Output: build/web-<name>, the folder to hand to the web run. One build serves one file: default -> default_surface.probe,
# list -> list_scroll.probe, selection -> selection.probe, textinput -> textinput.probe. Deletes nothing.
set -eu
FLUTTER="${FLUTTER:-flutter}"
name="${1:?usage: build_web.sh default|list|selection|textinput}"
case "$name" in
  default) screen="" ;;
  list) screen="--dart-define=PROBE_FIXTURE_LIST=true" ;;
  selection|textinput) screen="--dart-define=PROBE_FIXTURE_WIDGETS=$name" ;;
  *) echo "unknown build: $name" >&2; exit 2 ;;
esac
# $screen is empty or one flag without spaces, so leaving it unquoted is intended.
# shellcheck disable=SC2086
"$FLUTTER" build web --profile --no-pub --no-web-resources-cdn --dart-define=PROBE_AGENT=true $screen --output "build/web-$name"
echo "built build/web-$name"
