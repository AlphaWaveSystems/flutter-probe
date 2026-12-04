import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  tests: [
    ProbeTest('modifiers, budgets, retry and any-of', steps: [
      Optional(Tap(text: 'Rate this app')),
      Optional(Tap(text: 'Cerrar', ifVisible: true)),
      Optional(See('Maybe there')),
      Optional(WaitUntil.appears('Banner')),
      Within(Tap(text: 'Export'), seconds: 5),
      Within(WaitUntil.appears('Report ready'), seconds: 90),
      Within(See('Save', state: SeeState.enabled), seconds: 10),
      Within(See('Done'), seconds: 0.5),
      Retry(3, body: [
        Tap(text: 'Submit'),
        See('Success'),
      ]),
      SeeAnyOf(['Create Your Account', 'Confirm Your Details']),
      DontSeeAnyOf(['Error', 'Failed']),
      WaitUntilAnyOf(['Got it', 'Login', 'Home']),
      See('Home', state: SeeState.selected),
      See('Password', state: SeeState.filled),
      See('Search', state: SeeState.empty),
    ]),
  ],
)
class ModifiersRetryScreen {}
