import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

// Values with a newline, a tab, quotes, a backslash and ids with the separators the lexer allows.
@ProbeSuite(
  tests: [
    ProbeTest('two\nlines "quoted"', tags: ['@smoke', 'pull-request'], steps: [
      Open(),
      Type('line one\nline two\tTabbed', into: Field(id: 'user.name')),
      Tap(id: 'submit-btn'),
      Tap(selector: IdSel('screen:login')),
      See('a \\ backslash'),
      WaitUntil.idAppears('_spinner_2'),
      WaitFor.duration(0.5),
      SetLocation(-33.8, 151.2),
      Repeat(2, body: [Tap(text: 'Next')]),
      RunDart('final a = "x";\nfinal b = a;'),
    ], examples: Examples(
      headers: ['email', 'note'],
      rows: [
        ['a@b.com', 'two words'],
        ['', 'pipe | and "quote"'],
      ],
    )),
  ],
)
class EscapingScreen {}
