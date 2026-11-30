import 'dart:math';

/// A pairing code the app shows to the person, and when it stops working.
class PairingOffer {
  const PairingOffer({required this.code, required this.expiresAt});

  /// Eight digits, for example `48217305`. Show it as `4821 7305`.
  final String code;
  final DateTime expiresAt;

  /// `4821 7305`: the code in two groups, as it is easiest to read and type.
  String get display => '${code.substring(0, 4)} ${code.substring(4)}';
}

/// One pairing session at a time: a short code that Studio trades for the agent's token once, within a minute, in a few tries.
///
/// The session is opened by the app (the agent has no screen of its own), so only a person standing at the phone can open one. It ends on
/// the first right code, on expiry, after [maxAttempts] tries, or when the app closes it. Every request made while a session is open
/// counts as a try, right or wrong, readable or not, so a request cannot probe for free.
class ProbePairing {
  ProbePairing({
    this.ttl = const Duration(seconds: 60),
    this.maxAttempts = 5,
    Random? random,
    DateTime Function()? now,
  })  : _random = random ?? Random.secure(),
        _now = now ?? DateTime.now;

  final Duration ttl;
  final int maxAttempts;
  final Random _random;
  final DateTime Function() _now;

  String? _code;
  DateTime? _expiresAt;
  int _attempts = 0;

  /// Opens a session with a new code. An open session is replaced, so its code stops working.
  PairingOffer open() {
    final digits = StringBuffer();
    for (var i = 0; i < codeLength; i++) {
      digits.write(_random.nextInt(10));
    }
    _code = digits.toString();
    _expiresAt = _now().add(ttl);
    _attempts = 0;
    return PairingOffer(code: _code!, expiresAt: _expiresAt!);
  }

  /// Ends the session, if there is one.
  void close() {
    _code = null;
    _expiresAt = null;
    _attempts = 0;
  }

  /// Whether a session is open: a code exists, it has not expired and the tries are not used up.
  bool get isOpen {
    if (_code == null) return false;
    if (!_now().isBefore(_expiresAt!)) {
      close();
      return false;
    }
    return true;
  }

  /// Counts one try against the open session, before anything about the request is read, so requests that arrive together cannot exceed
  /// [maxAttempts]. Returns false when no session is open or this try is beyond the limit (and the session is then closed).
  bool takeAttempt() {
    if (!isOpen) return false;
    _attempts++;
    if (_attempts > maxAttempts) {
      close();
      return false;
    }
    return true;
  }

  /// Whether [presented] is the code of the open session. A right code ends the session (one use); a wrong one leaves it open until the
  /// tries run out. The comparison takes the same time wherever the codes differ.
  bool check(String presented) {
    final code = _code;
    if (code == null || !isOpen) return false;
    final ok = constantTimeEquals(code, presented);
    if (ok) {
      close();
    } else if (_attempts >= maxAttempts) {
      close();
    }
    return ok;
  }

  static const int codeLength = 8;
}

/// Compares two strings in time that depends on their length only, not on where they differ.
bool constantTimeEquals(String a, String b) {
  var diff = a.length ^ b.length;
  final length = a.length < b.length ? a.length : b.length;
  for (var i = 0; i < length; i++) {
    diff |= a.codeUnitAt(i) ^ b.codeUnitAt(i);
  }
  return diff == 0;
}
