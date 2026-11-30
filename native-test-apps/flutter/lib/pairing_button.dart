import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/flutter_probe_agent.dart';

/// "Pair with Studio": an app bar icon that shows the pairing code. The code card itself is the agent's (`ProbePairingOverlay`, wrapped around the
/// whole app in main.dart), which any app gets by wrapping its own app the same way and holding two fingers on the screen; an icon is for an app
/// that wants a visible control. Only meaningful in a build with PROBE_WIFI=true (the agent then listens on the network); elsewhere the card says so.
class PairWithStudioButton extends StatelessWidget {
  const PairWithStudioButton({super.key});

  @override
  Widget build(BuildContext context) {
    return IconButton(
      key: const ValueKey('pair_with_studio'),
      icon: const Icon(Icons.link),
      tooltip: 'Pair with Studio',
      onPressed: ProbePairingOverlay.show,
    );
  }
}
