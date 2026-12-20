#!/usr/bin/env bash
# Builds one tiny app that awaits ProbeAgent.start() for the web in each build mode, with and without --dart-define=PROBE_AGENT=true, and
# counts four strings in main.dart.js:
#   connecting to the CLI   a console text of the web start only: the agent's web code is in the build
#   refused on the web      the page's one release refusal line
#   BLOCKED                 the phone's release text (listed, not judged: a page never prints it)
#   PROBE_TOKEN             the phone's server code (it prints this): it must not be in any web build
# What it expects, in every build:
#   without the define            : none of them (the agent is left out)
#   debug or profile, with define : the web code present, no PROBE_TOKEN
#   release, with the define      : no web code, the refusal line present, no PROBE_TOKEN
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
printf '%-8s %-7s %22s %18s %8s %12s  %s\n' mode define 'connecting to the CLI' 'refused on the web' BLOCKED PROBE_TOKEN result
for mode in debug profile release; do
  for define in no yes; do
    args=(--"$mode" --no-web-resources-cdn --no-wasm-dry-run -o "build/$mode-$define")
    [ "$define" = yes ] && args+=(--dart-define=PROBE_AGENT=true)
    (cd "$APP" && "$FLUTTER" build web "${args[@]}" >/dev/null 2>&1)
    js="$APP/build/$mode-$define/main.dart.js"
    web=$(grep -o 'connecting to the CLI' "$js" | wc -l | tr -d ' ')
    ref=$(grep -o 'refused on the web' "$js" | wc -l | tr -d ' ')
    blk=$(grep -o BLOCKED "$js" | wc -l | tr -d ' ')
    tok=$(grep -o PROBE_TOKEN "$js" | wc -l | tr -d ' ')
    ok=no
    if [ "$tok" -ne 0 ]; then
      ok=no
    elif [ "$define" = no ]; then
      [ "$web" -eq 0 ] && [ "$ref" -eq 0 ] && ok=ok
    elif [ "$mode" = release ]; then
      [ "$web" -eq 0 ] && [ "$ref" -gt 0 ] && ok=ok
    else
      [ "$web" -gt 0 ] && ok=ok
    fi
    [ "$ok" = ok ] || fail=1
    printf '%-8s %-7s %22s %18s %8s %12s  %s\n' "$mode" "$define" "$web" "$ref" "$blk" "$tok" "$ok"
  done
done
[ "$fail" -eq 0 ] && echo "web_build_check: all six builds as expected" || { echo "web_build_check: UNEXPECTED result above" >&2; exit 1; }
