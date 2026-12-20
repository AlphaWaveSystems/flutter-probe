#!/bin/sh
# Builds the fixture for the web, one build per suite file (each file needs its own screen, chosen at compile time).
#   FLUTTER=/path/to/flutter sh probe-tests/web/build_web.sh <default|list|selection|textinput> [run]   (from native-test-apps/flutter)
# With `run` it then runs that build's file: probe test probe-tests/web/<file> --web-dir build/web-<name> (PROBE sets the probe binary).
# Output: build/web-<name>, the folder to hand to the web run. One build serves one file: default -> default_surface.probe,
# list -> list_scroll.probe, selection -> selection.probe, textinput -> textinput.probe. Deletes nothing.
set -eu
FLUTTER="${FLUTTER:-flutter}"
name="${1:?usage: build_web.sh default|list|selection|textinput}"
case "$name" in
  default) screen=""; file=default_surface ;;
  list) screen="--dart-define=PROBE_FIXTURE_LIST=true"; file=list_scroll ;;
  selection|textinput) screen="--dart-define=PROBE_FIXTURE_WIDGETS=$name"; file=$name ;;
  *) echo "unknown build: $name" >&2; exit 2 ;;
esac
# $screen is empty or one flag without spaces, so leaving it unquoted is intended.
# shellcheck disable=SC2086
"$FLUTTER" build web --profile --no-pub --no-web-resources-cdn --dart-define=PROBE_AGENT=true $screen --output "build/web-$name"
echo "built build/web-$name"
if [ "${2:-}" = "run" ]; then
  "${PROBE:-probe}" test "probe-tests/web/$file.probe" --web-dir "build/web-$name"
fi
