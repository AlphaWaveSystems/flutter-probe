#!/usr/bin/env bash
# Builds one tiny app that awaits ProbeAgent.start() for the web in each build mode, with and without --dart-define=PROBE_AGENT=true, and
# counts three strings in main.dart.js:
#   ProbeAgent(web)  the web start's own console text: the agent's web code is in the build
#   BLOCKED          the release refusal message of ProbeAgent.start()
#   PROBE_TOKEN      the phone's server code (it prints this): it must not be in any web build
# What it expects, in every build:
#   without the define            : none of the three (the agent is left out)
#   debug or profile, with define : ProbeAgent(web) present, no BLOCKED, no PROBE_TOKEN
#   release, with the define      : no ProbeAgent(web), BLOCKED present, no PROBE_TOKEN (only the refusal message is in)
# Run it by hand; it is not part of CI. It builds six times, so it takes a few minutes, and it needs the network for `flutter pub get`.
# Usage: tool/web_build_check.sh            (uses `flutter` on the PATH)
#        FLUTTER=/path/to/flutter tool/web_build_check.sh
# It makes its own temporary app under $TMPDIR and removes it at the end. It does not change this package or any other project.
set -eu

FLUTTER="${FLUTTER:-flutter}"
PKG="$(cd "$(dirname "$0")/.." && pwd)"
APP="$(mktemp -d "${TMPDIR:-/tmp}/probe-web-build-check.XXXXXX")"
trap 'rm -rf "$APP"' EXIT

echo "flutter: $("$FLUTTER" --version 2>/dev/null | head -1)"
echo "package: $PKG"

(cd "$APP" && "$FLUTTER" create --platforms web --project-name web_build_check . >/dev/null)
cat > "$APP/lib/main.dart" <<'DART'
import 'package:flutter/widgets.dart';
import 'package:flutter_probe_agent/flutter_probe_agent.dart';

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  await ProbeAgent.start();
  runApp(const Text('x', textDirection: TextDirection.ltr));
}
DART
# the dependency, as a path to this package
awk -v pkg="$PKG" '{ print } /^dependencies:/ { print "  flutter_probe_agent:"; print "    path: " pkg }' "$APP/pubspec.yaml" > "$APP/pubspec.new" && mv "$APP/pubspec.new" "$APP/pubspec.yaml"
(cd "$APP" && "$FLUTTER" pub get >/dev/null)

fail=0
printf '%-8s %-7s %16s %8s %12s  %s\n' mode define 'ProbeAgent(web)' BLOCKED PROBE_TOKEN result
for mode in debug profile release; do
  for define in no yes; do
    args=(--"$mode" --no-web-resources-cdn --no-wasm-dry-run -o "build/$mode-$define")
    [ "$define" = yes ] && args+=(--dart-define=PROBE_AGENT=true)
    (cd "$APP" && "$FLUTTER" build web "${args[@]}" >/dev/null 2>&1)
    js="$APP/build/$mode-$define/main.dart.js"
    web=$(grep -o 'ProbeAgent(web)' "$js" | wc -l | tr -d ' ')
    blk=$(grep -o BLOCKED "$js" | wc -l | tr -d ' ')
    tok=$(grep -o PROBE_TOKEN "$js" | wc -l | tr -d ' ')
    ok=no
    if [ "$tok" -ne 0 ]; then
      ok=no
    elif [ "$define" = no ]; then
      [ "$web" -eq 0 ] && [ "$blk" -eq 0 ] && ok=ok
    elif [ "$mode" = release ]; then
      [ "$web" -eq 0 ] && [ "$blk" -gt 0 ] && ok=ok
    else
      [ "$web" -gt 0 ] && [ "$blk" -eq 0 ] && ok=ok
    fi
    [ "$ok" = ok ] || fail=1
    printf '%-8s %-7s %16s %8s %12s  %s\n' "$mode" "$define" "$web" "$blk" "$tok" "$ok"
  done
done
[ "$fail" -eq 0 ] && echo "web_build_check: all six builds as expected" || { echo "web_build_check: UNEXPECTED result above" >&2; exit 1; }
