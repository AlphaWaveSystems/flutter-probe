import 'dart:js_interop';

import 'web_channel.dart';

// The browser side of the web start: a WebSocket client and the address bar. Only the SDK's `dart:js_interop`; no package.

@JS('WebSocket')
extension type _WebSocket._(JSObject _) implements JSObject {
  external _WebSocket(String url);
  external void send(String data);
  external void close();
  external set onmessage(JSFunction? f);
  external set onclose(JSFunction? f);
  external set onerror(JSFunction? f);
}

extension type _MessageEvent._(JSObject _) implements JSObject {
  external JSAny? get data;
}

class _Channel implements ProbeWebChannel {
  _Channel(this._socket);
  final _WebSocket _socket;
  @override
  void send(String message) => _socket.send(message);
  @override
  void close() => _socket.close();
}

/// Opens the browser WebSocket to [url]. A message that is not text is ignored. A failed or closed connection calls [onClose] once.
ProbeWebChannel openProbeWebChannel(String url, void Function(String message) onMessage, void Function() onClose) {
  final socket = _WebSocket(url);
  var closed = false;
  void ended() {
    if (closed) return;
    closed = true;
    onClose();
  }

  socket.onmessage = ((_MessageEvent e) {
    final data = e.data.dartify();
    if (data is String) onMessage(data);
  }).toJS;
  socket.onclose = ((JSAny _) => ended()).toJS;
  socket.onerror = ((JSAny _) => ended()).toJS;
  return _Channel(socket);
}

@JS('history')
external _History get _history;

@JS('location')
external _Location get _location;

extension type _History._(JSObject _) implements JSObject {
  external void replaceState(JSAny? state, String title, String url);
}

extension type _Location._(JSObject _) implements JSObject {
  external String get pathname;
  external String get search;
}

/// Removes the fragment from the address bar (the target and the token were in it): same path and query, no history entry.
void dropPageFragment() => _history.replaceState(null, '', '${_location.pathname}${_location.search}');
