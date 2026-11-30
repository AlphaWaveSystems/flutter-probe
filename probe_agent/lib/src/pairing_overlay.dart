import 'dart:async';

import 'package:flutter/widgets.dart';

import 'agent.dart';
import 'pairing.dart';

/// Shows the pairing code of [ProbeAgent.startPairing] in an app that has no screen for it, so Studio can connect with the code instead of a
/// token copied from a console. Wrap the app once, and hold two fingers on the screen to show the code:
///
/// ```dart
/// runApp(ProbePairingOverlay(child: MyApp()));
/// ```
///
/// It needs no icon, no Navigator, no Material and no change to the app's layout: it draws its card above the app. It does nothing at all
/// (it returns [child] as it is) in a build without the agent (`--dart-define=PROBE_AGENT=true`), so it can stay in the code. To show the
/// code from the app's own debug menu instead, call [ProbePairingOverlay.show].
///
/// The agent opens the session only when asked, so only a person at the phone can open one: the card is what asks. Closing the card, or
/// removing the overlay from the tree, ends the session.
class ProbePairingOverlay extends StatefulWidget {
  ProbePairingOverlay({
    super.key,
    required this.child,
    this.holdFor = const Duration(milliseconds: 800),
    bool? enabled,
    this.startPairing = ProbeAgent.startPairing,
    this.stopPairing = ProbeAgent.stopPairing,
  }) : enabled = enabled ?? isProbeEnabled;

  final Widget child;

  /// How long two fingers must stay on the screen.
  final Duration holdFor;

  /// False in a build without the agent: the widget then returns [child] and nothing else.
  final bool enabled;

  /// What opens and ends the session. They are the agent's; a test passes its own.
  final PairingOffer? Function() startPairing;
  final void Function() stopPairing;

  /// Shows the card, as if two fingers had been held. Does nothing when no [ProbePairingOverlay] is in the tree or it is not enabled.
  static void show() => _ProbePairingOverlayState._current?._open();

  @override
  State<ProbePairingOverlay> createState() => _ProbePairingOverlayState();
}

class _ProbePairingOverlayState extends State<ProbePairingOverlay> {
  static _ProbePairingOverlayState? _current;

  final Set<int> _pointers = {};
  Timer? _hold;
  Timer? _tick;
  bool _open_ = false;
  PairingOffer? _offer;
  int _secondsLeft = 0;

  @override
  void initState() {
    super.initState();
    if (widget.enabled) _current = this;
  }

  @override
  void dispose() {
    _hold?.cancel();
    _tick?.cancel();
    if (_open_) widget.stopPairing();
    if (_current == this) _current = null;
    super.dispose();
  }

  void _open() {
    if (!mounted || _open_) return;
    final offer = widget.startPairing();
    setState(() {
      _open_ = true;
      _offer = offer;
      _secondsLeft = offer == null ? 0 : _remaining(offer);
    });
    _tick?.cancel();
    if (offer != null) {
      _tick = Timer.periodic(const Duration(seconds: 1), (_) {
        if (!mounted) return;
        setState(() => _secondsLeft = _remaining(offer));
        if (_secondsLeft <= 0) _tick?.cancel();
      });
    }
  }

  int _remaining(PairingOffer offer) {
    final left = offer.expiresAt.difference(DateTime.now()).inSeconds;
    return left < 0 ? 0 : left;
  }

  void _close() {
    _tick?.cancel();
    if (_open_) widget.stopPairing();
    setState(() {
      _open_ = false;
      _offer = null;
      _secondsLeft = 0;
    });
  }

  // Two fingers on the screen start the hold; fewer than two end it. When the time is up the hold has not been ended, so the card opens.
  void _down(PointerDownEvent e) {
    _pointers.add(e.pointer);
    if (_pointers.length >= 2) _hold ??= Timer(widget.holdFor, _open);
  }

  void _up(PointerEvent e) {
    _pointers.remove(e.pointer);
    if (_pointers.length < 2) {
      _hold?.cancel();
      _hold = null;
    }
  }

  @override
  Widget build(BuildContext context) {
    if (!widget.enabled) return widget.child;
    return Listener(
      behavior: HitTestBehavior.translucent,
      onPointerDown: _down,
      onPointerUp: _up,
      onPointerCancel: _up,
      child: Stack(
        textDirection: TextDirection.ltr,
        children: [
          Positioned.fill(child: widget.child),
          if (_open_) Positioned.fill(child: _PairingCard(offer: _offer, secondsLeft: _secondsLeft, onClose: _close)),
        ],
      ),
    );
  }
}

class _PairingCard extends StatelessWidget {
  const _PairingCard({required this.offer, required this.secondsLeft, required this.onClose});

  final PairingOffer? offer;
  final int secondsLeft;
  final VoidCallback onClose;

  @override
  Widget build(BuildContext context) {
    const dark = Color(0xFF1B1B1F);
    final expired = offer != null && secondsLeft <= 0;
    final lines = <Widget>[
      const Text('Pair with Studio', key: ValueKey('probe_pair_title'), style: TextStyle(fontSize: 20, fontWeight: FontWeight.w600)),
      const SizedBox(height: 14),
    ];
    if (offer == null) {
      lines.add(const Text('Pairing needs the agent on the network: build the app with PROBE_WIFI=true.', key: ValueKey('probe_pair_unavailable'), textAlign: TextAlign.center));
    } else {
      lines.addAll([
        const Text('Type this code in Studio:'),
        const SizedBox(height: 12),
        Text(expired ? 'expired' : offer!.display, key: const ValueKey('probe_pair_code'), style: const TextStyle(fontSize: 36, letterSpacing: 2, fontWeight: FontWeight.w500)),
        const SizedBox(height: 12),
        Text(expired ? 'Hold two fingers again for a new code' : 'Valid for $secondsLeft s', key: const ValueKey('probe_pair_left')),
      ]);
    }
    lines.addAll([
      const SizedBox(height: 18),
      GestureDetector(
        key: const ValueKey('probe_pair_close'),
        behavior: HitTestBehavior.opaque,
        onTap: onClose,
        child: const Padding(padding: EdgeInsets.symmetric(horizontal: 18, vertical: 10), child: Text('Close', style: TextStyle(fontSize: 16, fontWeight: FontWeight.w600, color: Color(0xFF3F51B5)))),
      ),
    ]);
    return Directionality(
      textDirection: TextDirection.ltr,
      child: DefaultTextStyle(
        style: const TextStyle(color: dark, fontSize: 16, decoration: TextDecoration.none, fontWeight: FontWeight.normal),
        // The dimmed area fills the screen and takes the touches, so the app under the card is not tapped by accident.
        child: Container(
          color: const Color(0x99000000),
          alignment: Alignment.center,
          padding: const EdgeInsets.all(24),
          child: Container(
            padding: const EdgeInsets.fromLTRB(28, 24, 28, 12),
            decoration: BoxDecoration(color: const Color(0xFFF4F1F8), borderRadius: BorderRadius.circular(24)),
            child: Column(mainAxisSize: MainAxisSize.min, crossAxisAlignment: CrossAxisAlignment.center, children: lines),
          ),
        ),
      ),
    );
  }
}
