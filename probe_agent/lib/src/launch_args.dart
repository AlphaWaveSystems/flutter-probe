/// The launch arguments the app was started with by FlutterProbe (`open the app with "..."`, `project.launch_arguments` in probe.yaml).
///
/// Why this is reported and not read: Dart has no access to the process arguments of an iOS app or to the intent extras of an Android
/// activity (`main(args)`, `Platform.executableArguments` and `Platform.environment` are empty for them), and the agent is a pure Dart
/// package with no native code. So the CLI, which passed the arguments to the OS, tells the agent over the connection what it passed:
/// iOS process arguments as written (`-ui_test`, `mode=fast`), Android extras as `key=value` (a string extra) or a bare `key` (a true
/// boolean extra). They arrive when the CLI connects to the app after a launch, a moment after `main` ran, so read them with
/// [ProbeLaunchArguments.listenable] or [ProbeLaunchArguments.waitFor], not once at the top of `main`. An app started by hand, or by a CLI
/// that passed no arguments, has none.
library;

import 'dart:async' show Completer, Timer;

import 'package:flutter/foundation.dart' show ValueListenable, ValueNotifier, visibleForTesting;

/// At most [maxCount] arguments of at most [maxLength] characters each are kept; the CLI never sends more.
class ProbeLaunchArguments {
  ProbeLaunchArguments._();

  static const int maxCount = 64;
  static const int maxLength = 1024;

  static final ValueNotifier<List<String>> _notifier = ValueNotifier<List<String>>(const <String>[]);

  /// The arguments the CLI reported for this launch (empty until it does; never null).
  static List<String> get current => _notifier.value;

  /// Notifies when the CLI reports the arguments, so a widget can rebuild with them.
  static ValueListenable<List<String>> get listenable => _notifier;

  /// Whether [name] was passed: as the whole argument (`mode`, `-ui_test`) or as the key of a `name=value` argument.
  static bool has(String name) =>
      current.any((a) => a == name || a.startsWith('$name='));

  /// The value of the first `key=value` argument, an empty string for a bare `key`, null when [key] was not passed.
  static String? value(String key) {
    for (final a in current) {
      if (a == key) return '';
      if (a.startsWith('$key=')) return a.substring(key.length + 1);
    }
    return null;
  }

  /// Completes with the arguments as soon as the CLI has reported some, or with an empty list after [timeout] (an app started without arguments).
  static Future<List<String>> waitFor({Duration timeout = const Duration(seconds: 10)}) {
    if (current.isNotEmpty) return Future.value(current);
    final done = Completer<List<String>>();
    void listener() {
      if (current.isNotEmpty && !done.isCompleted) done.complete(current);
    }

    _notifier.addListener(listener);
    final timer = Timer(timeout, () {
      if (!done.isCompleted) done.complete(const <String>[]);
    });
    return done.future.whenComplete(() {
      timer.cancel();
      _notifier.removeListener(listener);
    });
  }

  /// Called by the agent when the CLI reports the arguments. A value that is not a list of non-empty strings within the limits is refused.
  static bool report(Object? raw) {
    if (raw is! List || raw.length > maxCount) return false;
    final out = <String>[];
    for (final a in raw) {
      if (a is! String || a.isEmpty || a.length > maxLength) return false;
      out.add(a);
    }
    _notifier.value = List.unmodifiable(out);
    return true;
  }

  @visibleForTesting
  static void resetForTest() => _notifier.value = const <String>[];
}
