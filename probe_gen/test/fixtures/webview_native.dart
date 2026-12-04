import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  tests: [
    ProbeTest('webview steps', steps: [
      Open(),
      TapInWebView(text: 'Contact support'),
      TapInWebView(css: '#submit'),
      TapInWebView(text: 'Pay', page: 'checkout'),
      TypeInWebView('hello', css: '#message'),
      TypeInWebView('42', text: 'Quantity', page: 'order form'),
      SeeInWebView(text: 'Getting Started'),
      DontSeeInWebView(css: '.error'),
      WaitUntilInWebView(text: 'Message sent'),
      WaitUntilInWebView(css: '#result', page: 'help'),
      StoreWebViewText('#total', as: 'total'),
      StoreWebViewText('#total', as: 'order_total', page: 'checkout'),
    ]),
    ProbeTest('native steps', steps: [
      TapNative('Choose from Gallery'),
      TypeNative('wifi', into: 'Search settings'),
      SeeNative('IMG_0001.jpg'),
      DontSeeNative('Error'),
    ]),
  ],
)
class WebviewNativeScreen {}
