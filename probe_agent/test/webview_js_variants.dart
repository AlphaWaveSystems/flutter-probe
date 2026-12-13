import 'package:flutter/widgets.dart';

// A widget with the name `WebViewWidget` that is NOT built the way webview_flutter's is: it has no `platform`. The agent finds a WebView by the name of the class
// and reads the controller at `platform.params.controller`; this is what a package that moves that path looks like.
class WebViewWidget extends StatelessWidget {
  const WebViewWidget({super.key});

  @override
  Widget build(BuildContext context) => const SizedBox(width: 100, height: 100);
}
