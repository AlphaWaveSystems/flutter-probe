import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  tests: [
    ProbeTest('press every key', steps: [
      Tap(id: 'search_field'),
      Type('flutter'),
      Press('enter'),
      Press('tab'),
      Press('escape'),
      Press('backspace'),
      Press('space'),
      Press('up'),
      Press('down'),
      Press('left'),
      Press('right'),
      Press('home'),
    ]),
  ],
)
class PressKeysScreen {}
