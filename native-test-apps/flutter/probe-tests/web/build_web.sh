#!/usr/bin/env bash
# Builds the fixture for the web, one build per suite file (each file needs its own screen, chosen at compile time).
#   FLUTTER=/path/to/flutter bash probe-tests/web/build_web.sh <default|list|selection|textinput>   (from native-test-apps/flutter)
# Output: build/web-<name>, the folder to hand to the web run. One build serves one file: default -> default_surface.probe,
# list -> list_scroll.probe, selection -> selection.probe, textinput -> textinput.probe.
set -euo pipefail
FLUTTER="${FLUTTER:-flutter}"
name="${1:?usage: build_web.sh default|list|selection|textinput}"
defines=(--dart-define=PROBE_AGENT=true)
case "$name" in
  default) ;;
  list) defines+=(--dart-define=PROBE_FIXTURE_LIST=true) ;;
  selection|textinput) defines+=(--dart-define=PROBE_FIXTURE_WIDGETS="$name") ;;
  *) echo "unknown build: $name" >&2; exit 2 ;;
esac
"$FLUTTER" build web --profile --no-pub --no-web-resources-cdn "${defines[@]}" --output "build/web-$name"
echo "built build/web-$name"
