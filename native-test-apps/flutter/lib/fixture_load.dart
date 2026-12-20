// The busy work of the load screen (probe-tests/load/), plain Dart that runs on every platform, moved out of main.dart unchanged apart from the names.
// burnForever is the entry point of the second isolate in PROBE_FIXTURE_LOAD_MODE=isolate (started by fixture_native_io.dart).

/// Burns CPU for about [budget] and churns the allocator, so the garbage collector runs too. Returns a value so the work is not
/// optimised away.
int burnSlice(Duration budget) {
  final sw = Stopwatch()..start();
  var x = 1;
  while (sw.elapsed < budget) {
    x = (x * 1103515245 + 12345) & 0x7fffffff;
    if (x % 64 == 0) {
      final junk = List<int>.filled(4096, x);
      x ^= junk.length;
    }
  }
  return x;
}

/// The entry point of the background isolate in PROBE_FIXTURE_LOAD_MODE=isolate.
void burnForever(Object? _) {
  while (true) {
    burnSlice(const Duration(milliseconds: 40));
  }
}
