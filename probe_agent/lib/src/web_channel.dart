/// One open connection from a page to the CLI: what the web start sends answers through, and closes.
abstract class ProbeWebChannel {
  /// Sends one text message to the CLI.
  void send(String message);

  /// Closes the connection. The agent never opens another one.
  void close();
}

/// Opens a connection to [url] and calls [onMessage] with each text message and [onClose] once when it ends (closed or failed).
/// The real one is in web_platform_web.dart; a test passes its own, which is how a test sees that nothing was opened.
typedef WebChannelOpener = ProbeWebChannel Function(String url, void Function(String message) onMessage, void Function() onClose);
