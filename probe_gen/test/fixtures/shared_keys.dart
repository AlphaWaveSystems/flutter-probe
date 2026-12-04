import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

/// The one place the widget keys are written. The screen builds its fields
/// with `ValueKey(LoginKeys.email)` and the tests below read the same
/// constants, so renaming or removing a constant breaks the build instead of
/// leaving a test that looks for an id nothing has.
abstract final class LoginKeys {
  static const email = 'email_field';
  static const password = 'password_field';
  static const submit = 'submit_button';
}

@ProbeSuite(
  name: 'Shared keys',
  tests: [
    ProbeTest('keys come from one constant', steps: [
      Open(),
      Tap(id: LoginKeys.email),
      Type('alice@example.com', into: Field(id: LoginKeys.email)),
      Tap(selector: IdSel(LoginKeys.password)),
      See.id(LoginKeys.submit, state: SeeState.enabled),
      WaitUntil.idAppears(LoginKeys.submit),
      Tap(id: LoginKeys.submit),
    ]),
  ],
)
class SharedKeysScreen {}
