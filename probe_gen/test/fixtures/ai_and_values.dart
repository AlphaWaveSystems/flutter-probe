import 'package:flutter_probe_annotation/flutter_probe_annotation.dart';

@ProbeSuite(
  tests: [
    ProbeTest('ai steps and value checks', steps: [
      SeeWithAi('the checkout total looks correct'),
      Optional(SeeWithAi('the banner is readable')),
      AssertNoDefects(),
      AssertNoDefects(visual: false),
      ReadWithAi('the 6-digit OTP code', into: 'otp'),
      Type('<otp>', into: TextSel('Code')),
      AssertValue.equals('<otp>', '123456'),
      AssertValue.contains('<plan>', 'pro'),
      AssertValue.notEquals('<a>', '<b>'),
      AssertValue.notContains('<a>', 'x'),
      AssertValue.isEmpty('<note>'),
      AssertValue.isNotEmpty('<name>'),
      StoreText(TextSel('Price'), as: 'price'),
      Fail('should not get here'),
    ]),
  ],
)
class AiAndValuesScreen {}
