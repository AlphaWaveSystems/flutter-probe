import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter_probe_agent/flutter_probe_agent.dart';

/// "Pair with Studio": opens a pairing session on the agent and shows its code for the minute it works, so Studio can connect with the
/// code instead of a token copied from the console. The agent has no screen of its own, so this is the reference for how an app shows it.
/// Only meaningful in a build with PROBE_WIFI=true (the agent then listens on the network); elsewhere the dialog says so.
class PairWithStudioButton extends StatelessWidget {
  const PairWithStudioButton({super.key});

  @override
  Widget build(BuildContext context) {
    return IconButton(
      key: const ValueKey('pair_with_studio'),
      icon: const Icon(Icons.link),
      tooltip: 'Pair with Studio',
      onPressed: () => showDialog<void>(context: context, barrierDismissible: false, builder: (_) => const _PairingDialog()),
    );
  }
}

class _PairingDialog extends StatefulWidget {
  const _PairingDialog();

  @override
  State<_PairingDialog> createState() => _PairingDialogState();
}

class _PairingDialogState extends State<_PairingDialog> {
  PairingOffer? _offer;
  Timer? _timer;
  int _secondsLeft = 0;

  @override
  void initState() {
    super.initState();
    _offer = ProbeAgent.startPairing();
    final offer = _offer;
    if (offer != null) {
      _secondsLeft = offer.expiresAt.difference(DateTime.now()).inSeconds;
      _timer = Timer.periodic(const Duration(seconds: 1), (_) {
        final left = offer.expiresAt.difference(DateTime.now()).inSeconds;
        if (left <= 0) {
          _timer?.cancel();
          setState(() => _secondsLeft = 0);
        } else {
          setState(() => _secondsLeft = left);
        }
      });
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    ProbeAgent.stopPairing();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final offer = _offer;
    return AlertDialog(
      title: const Text('Pair with Studio'),
      content: offer == null
          ? const Text('Pairing needs the agent on the network: build the app with PROBE_WIFI=true.', key: ValueKey('pair_unavailable'))
          : Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                const Text('Type this code in Studio:'),
                const SizedBox(height: 12),
                Text(
                  _secondsLeft > 0 ? offer.display : 'expired',
                  key: const ValueKey('pair_code'),
                  style: const TextStyle(fontSize: 36, fontFeatures: [FontFeature.tabularFigures()], letterSpacing: 2),
                ),
                const SizedBox(height: 12),
                Text(_secondsLeft > 0 ? 'Valid for $_secondsLeft s' : 'Open this screen again for a new code', key: const ValueKey('pair_left')),
              ],
            ),
      actions: [TextButton(key: const ValueKey('pair_close'), onPressed: () => Navigator.of(context).pop(), child: const Text('Close'))],
    );
  }
}
