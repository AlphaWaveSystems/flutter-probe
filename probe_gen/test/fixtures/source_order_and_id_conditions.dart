import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

// The generated file lists these in the order they are written here: a
// function, then a class, then a function again (not classes first).
@ProbeTest('first, on a function', steps: [
  Open(),
  If('#promo_banner', then: [Tap(text: 'Close')], otherwise: [Log('no promo')]),
])
void first() {}

@ProbeSuite(
  tests: [
    ProbeTest('second, in a suite', steps: [
      If('#cookie-bar.accept', then: [Tap(id: 'accept')]),
      If('Welcome', then: [Tap(text: 'Skip')]),
    ]),
  ],
)
class SecondSuite {}

@ProbeTest('third, on a function', steps: [
  If('#outer', then: [
    If('#inner_1', then: [Tap(text: 'Inner')]),
  ]),
])
void third() {}
