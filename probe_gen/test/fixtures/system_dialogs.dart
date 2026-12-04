import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  tests: [
    ProbeTest('system dialogs', steps: [
      TapSystemDialog('Allow'),
      TapSystemDialog('OK', title: 'Apple Account'),
      TypeSystemField(r'$PROBE_SANDBOX_PASSWORD', field: 'Password'),
      TypeSystemField('user', field: 'Email', title: 'Sign In'),
      SeeSystemDialog(title: 'Sign in to Apple Account'),
      SeeSystemDialog(),
      DontSeeSystemDialog(title: 'Notifications'),
      WaitSystemDialog(title: 'Notifications'),
      WaitSystemDialog(title: 'Notifications', appears: false),
      DismissSystemDialog(),
      DismissSystemDialog(title: 'Rate us'),
      SignInSandboxTester(),
      Optional(TapSystemDialog('Allow')),
    ]),
  ],
)
class SystemDialogsScreen {}
