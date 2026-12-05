import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  uses: ['recipes/auth.probe'],
  tests: [
    ProbeTest('language and device settings', steps: [
      SetLanguage('de'),
      Tap(selector: L10nSel('saveButton')),
      See.selector(L10nSel('title')),
      Type('x', into: L10nSel('searchHint')),
      SetLanguage('pt-BR'),
      SetAppearance(Appearance.dark),
      SetAppearance(Appearance.auto),
      SeeAppearance(Appearance.dark),
      SeeAppearance(Appearance.light, negated: true),
      SetAirplaneMode(on: true),
      SetAirplaneMode(on: false),
      ClearKeychain(),
      BackgroundApp(),
      BackgroundApp(seconds: 3),
      ForegroundApp(),
      AddMedia('fixtures/photo.jpg'),
    ]),
  ],
)
class L10nSettingsScreen {}

@ProbeSuite(uses: ['recipes/auth.probe', 'recipes/profile.probe'])
class SecondSuite {}
