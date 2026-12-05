/// The full step DSL for ProbeScript. Each subclass of [Step] corresponds to
/// exactly one ProbeScript construct and has a fully `const` constructor so
/// it can be used inside annotations.
library;

import 'selectors.dart';

/// Base type for every test step.
sealed class Step {
  const Step();
}

// ---- App lifecycle ----

/// Emits: `open the app`, or `open the app "com.example.other"` for another
/// app and `open the app "com.example.other" with "arg1" "arg2"` with launch
/// arguments (FP-242). With no [appId] the app under test opens (and [args]
/// are its launch arguments: `open the app with "--reset"`).
class Open extends Step {
  /// The id of another app to open (an Android package or an iOS bundle id).
  final String? appId;

  /// Launch arguments, written after `with`, one string each.
  final List<String> args;
  const Open({this.appId, this.args = const []});
}

/// Emits: `open link "url"`, or `open link "url" in the app` when [inApp] is
/// true (FP-242): the URL is routed to the app under test.
class OpenLink extends Step {
  final String url;
  final bool inApp;
  const OpenLink(this.url, {this.inApp = false});
}

/// Emits: `close the app`.
class Close extends Step {
  const Close();
}

/// Emits: `restart the app`. Force-stops and relaunches preserving data.
class Restart extends Step {
  const Restart();
}

/// Emits: `kill the app`. Force-stops without relaunching. With [appId] the
/// step names another app: `kill the app "com.example.other"` (FP-242).
class Kill extends Step {
  final String? appId;
  const Kill({this.appId});
}

/// Emits: `clear app data`. Destructive: wipes app storage and relaunches.
/// With [appId] it clears another app's data: `clear app data "com.example.other"`
/// (FP-242).
class ClearAppData extends Step {
  final String? appId;
  const ClearAppData({this.appId});
}

// ---- Tap-family actions ----

/// Emits: `tap "Text"` or `tap #id` (with optional `if visible` suffix).
///
/// [state] adds a state word after the selector, `tap "Save" enabled`: the
/// widget must also be in that state (FP-242). [at] taps a place inside the
/// widget, `tap "Map" at 25%, 75%`; it takes [ScreenPoint.percent] only.
/// [times] (2 to 50) repeats the tap, `tap "Item" 3 times every 200 ms`, with
/// [everyMs] (1 to 10000, 100 when left out) between two taps.
class Tap extends Step {
  final String? text;
  final String? id;
  final Selector? selector;
  final bool ifVisible;
  final SeeState state;
  final ScreenPoint? at;
  final int? times;
  final int? everyMs;
  const Tap(
      {this.text,
      this.id,
      this.selector,
      this.ifVisible = false,
      this.state = SeeState.none,
      this.at,
      this.times,
      this.everyMs})
      : assert(text != null || id != null || selector != null,
            'Tap requires text:, id:, or selector:');
}

/// Emits: `double tap "X"`. [state] and [at] as in [Tap] (FP-242).
class DoubleTap extends Step {
  final String? text;
  final String? id;
  final Selector? selector;
  final SeeState state;
  final ScreenPoint? at;
  const DoubleTap(
      {this.text,
      this.id,
      this.selector,
      this.state = SeeState.none,
      this.at})
      : assert(text != null || id != null || selector != null);
}

/// Emits: `long press "X"`. [state] and [at] as in [Tap] (FP-242).
class LongPress extends Step {
  final String? text;
  final String? id;
  final Selector? selector;
  final SeeState state;
  final ScreenPoint? at;
  const LongPress(
      {this.text,
      this.id,
      this.selector,
      this.state = SeeState.none,
      this.at})
      : assert(text != null || id != null || selector != null);
}

/// A place on the screen (FP-242): a share of the screen, `ScreenPoint.percent(50, 25)`
/// written `50%, 25%` (each from 0 to 100), or logical pixels from the top-left,
/// `ScreenPoint.pixels(120, 300)` written `120, 300`.
class ScreenPoint {
  final num x;
  final num y;
  final bool isPercent;
  const ScreenPoint.percent(this.x, this.y) : isPercent = true;
  const ScreenPoint.pixels(this.x, this.y) : isPercent = false;
}

/// Emits: `tap at 50%, 50%` or `tap at 120, 300`. With [times] (2 to 50) it
/// repeats the tap, `tap at 50%, 50% 5 times every 200 ms`; [everyMs] is the
/// wait between two taps (1 to 10000, 100 when left out). FP-242.
class TapAt extends Step {
  final ScreenPoint point;
  final int? times;
  final int? everyMs;
  const TapAt(this.point, {this.times, this.everyMs});
}

/// Emits: `double tap at 50%, 50%` (FP-242).
class DoubleTapAt extends Step {
  final ScreenPoint point;
  const DoubleTapAt(this.point);
}

/// Emits: `long press at 50%, 50%` (FP-242).
class LongPressAt extends Step {
  final ScreenPoint point;
  const LongPressAt(this.point);
}

/// The hardware keys [PressDeviceKey] presses.
enum DeviceKey { lock, power, volumeUp, volumeDown }

/// Emits: `press lock`, `press power`, `press volume up` or
/// `press volume down` (FP-242): the hardware keys of the device.
class PressDeviceKey extends Step {
  final DeviceKey key;
  const PressDeviceKey(this.key);
}

/// Emits: `press <key>`, and `press enter` for the keyboard action key.
///
/// [key] is one of `tab`, `escape`, `backspace`, `space`, `up`, `down`,
/// `left`, `right` (the eight keys the agent presses through the focus
/// system or the focused text field), `enter` (the keyboard action key on
/// the focused text field) or `home` (the Home button: the app goes to the
/// background). Any other key fails the build with an error naming the step
/// and the key, because ProbeScript would read the line as a recipe call.
/// Use [GoBack] for the platform back gesture.
class Press extends Step {
  final String key; // tab | escape | backspace | space | up | down | left | right | enter | home
  const Press(this.key);
}

/// Emits: `go back`. Equivalent to the platform back gesture.
class GoBack extends Step {
  const GoBack();
}

// ---- Text input ----

/// Emits: `type "text"` or `type "text" into #target`.
class Type extends Step {
  final String text;
  final Selector? into;
  final bool ifVisible;
  const Type(this.text, {this.into, this.ifVisible = false});
}

/// Emits: `clear "X"` — clears the value of a field.
class Clear extends Step {
  final String? text;
  final String? id;
  final Selector? selector;
  final SeeState state;
  const Clear({this.text, this.id, this.selector, this.state = SeeState.none})
      : assert(text != null || id != null || selector != null);
}

/// Emits: `erase 5 characters`, or `erase characters` with no [count]
/// (FP-242): backspaces the focused field [count] times (1 to 100; 50 when
/// left out).
class Erase extends Step {
  final int? count;
  const Erase([this.count]);
}

/// Emits: `copy text of "X"` (FP-242): the text a widget shows goes on the
/// device clipboard and into `<clipboard>`. Differs from [CopyToClipboard],
/// which copies a fixed text.
class CopyText extends Step {
  final Selector selector;
  const CopyText(this.selector);
}

// ---- Scroll / swipe / drag ----

/// Direction for [Swipe] and [Scroll].
enum Direction { up, down, left, right }

/// Emits: `swipe up` / `swipe down "X"`.
///
/// [startPercent] adds `from N percent` (where the swipe starts, counted from
/// the edge it starts at, 1 to 100; only with [on]) and [distancePercent]
/// adds `over N percent` (how far it travels, 1 to 100, 50 when left out):
/// `Swipe.up(on: TextSel('Feed'), startPercent: 80, distancePercent: 30)`
/// writes `swipe up "Feed" from 80 percent over 30 percent` (FP-242).
class Swipe extends Step {
  final Direction direction;
  final Selector? on;
  final int? startPercent;
  final int? distancePercent;
  const Swipe(this.direction, {this.on, this.startPercent, this.distancePercent});
  const Swipe.up({Selector? on, int? startPercent, int? distancePercent})
      : this(Direction.up,
            on: on, startPercent: startPercent, distancePercent: distancePercent);
  const Swipe.down({Selector? on, int? startPercent, int? distancePercent})
      : this(Direction.down,
            on: on, startPercent: startPercent, distancePercent: distancePercent);
  const Swipe.left({Selector? on, int? startPercent, int? distancePercent})
      : this(Direction.left,
            on: on, startPercent: startPercent, distancePercent: distancePercent);
  const Swipe.right({Selector? on, int? startPercent, int? distancePercent})
      : this(Direction.right,
            on: on, startPercent: startPercent, distancePercent: distancePercent);
}

/// Emits: `swipe from 50%, 80% to 50%, 20%` (FP-242): a swipe between two
/// places of the screen. Both points use the same unit. [overMs] is the time
/// the swipe takes (1 to 10000), written `over 300 ms`.
class SwipeBetween extends Step {
  final ScreenPoint from;
  final ScreenPoint to;
  final int? overMs;
  const SwipeBetween(this.from, this.to, {this.overMs});
}

/// Emits: `scroll up` / `scroll down "Container"`.
///
/// [until] keeps scrolling until that widget shows: `Scroll.down(until:
/// TextSel('Terms'))` writes `scroll down until "Terms" appears` (FP-242).
/// It takes a text or an id selector.
class Scroll extends Step {
  final Direction direction;
  final Selector? on;
  final Selector? until;
  const Scroll(this.direction, {this.on, this.until});
  const Scroll.up({Selector? on, Selector? until})
      : this(Direction.up, on: on, until: until);
  const Scroll.down({Selector? on, Selector? until})
      : this(Direction.down, on: on, until: until);
  const Scroll.left({Selector? on, Selector? until})
      : this(Direction.left, on: on, until: until);
  const Scroll.right({Selector? on, Selector? until})
      : this(Direction.right, on: on, until: until);
}

/// Emits: `drag "from" to "to"`.
class Drag extends Step {
  final Selector from;
  final Selector to;
  const Drag({required this.from, required this.to});
}

/// Emits: `pinch in` / `pinch out`.
///
/// Not yet supported by the FlutterProbe runtime — the Go-side parser has
/// no `pinch` case and the emitted text will be misparsed as a recipe
/// call. Will be re-enabled in a future release that wires runtime support.
@Deprecated('Not yet supported by the runtime — coming in a future release')
class Pinch extends Step {
  final bool zoomIn;
  const Pinch({this.zoomIn = false});
}

/// Emits: `rotate portrait` / `rotate landscape` / `rotate <name>`.
class Rotate extends Step {
  final String orientation;
  const Rotate(this.orientation);
  const Rotate.portrait() : this('portrait');
  const Rotate.landscape() : this('landscape');
}

/// Emits: `set orientation portrait` (FP-242), the Maestro spelling of
/// [Rotate]: the same change with the value required.
class SetOrientation extends Step {
  final String orientation;
  const SetOrientation(this.orientation);
  const SetOrientation.portrait() : this('portrait');
  const SetOrientation.landscape() : this('landscape');
}

/// Emits: `set dark mode on` / `set dark mode off` (FP-242), the Maestro
/// spelling of `set appearance dark` and `set appearance light`.
class SetDarkMode extends Step {
  final bool on;
  const SetDarkMode(this.on);
}

/// Emits: `set font scale 1.3` for an Android factor (0.5 to 3.0) or
/// `set font scale "accessibility-large"` for an iOS simulator content size
/// category (FP-242). Which one fits the device is checked when the step runs.
class SetFontScale extends Step {
  final double? factor;
  final String? category;
  const SetFontScale.factor(double this.factor) : category = null;
  const SetFontScale.category(String this.category) : factor = null;
}

/// Emits: `toggle appearance` (FP-242): light becomes dark and dark becomes
/// light.
class ToggleAppearance extends Step {
  const ToggleAppearance();
}

/// Emits: `toggle airplane mode` (FP-242): on becomes off and off becomes on
/// (an Android emulator only).
class ToggleAirplaneMode extends Step {
  const ToggleAirplaneMode();
}

/// Emits: `start recording` or `start recording "name"` (FP-242): records the
/// screen into the video folder; [name] is the file name without its extension
/// (the test name when left out).
class StartRecording extends Step {
  final String? name;
  const StartRecording([this.name]);
}

/// Emits: `stop recording` (FP-242): ends the recording [StartRecording] began.
class StopRecording extends Step {
  const StopRecording();
}

/// Emits: `toggle "X"`.
class Toggle extends Step {
  final String name;
  const Toggle(this.name);
}

/// Emits: `shake`. Triggers a device shake gesture (simulators only).
class Shake extends Step {
  const Shake();
}

// ---- Permissions ----

/// Emits: `allow permission "name"`.
class AllowPermission extends Step {
  final String name;
  const AllowPermission(this.name);
}

/// Emits: `deny permission "name"`.
class DenyPermission extends Step {
  final String name;
  const DenyPermission(this.name);
}

/// Emits: `unset permission "name"` (FP-242): back to "not asked yet", so the
/// OS prompts again.
class UnsetPermission extends Step {
  final String name;
  const UnsetPermission(this.name);
}

/// Emits: `unset all permissions` (FP-242).
class UnsetAllPermissions extends Step {
  const UnsetAllPermissions();
}

/// Emits: `grant all permissions`.
class GrantAllPermissions extends Step {
  const GrantAllPermissions();
}

/// Emits: `revoke all permissions`.
class RevokeAllPermissions extends Step {
  const RevokeAllPermissions();
}

// ---- Clipboard / device control ----

/// Emits: `copy "text" to clipboard`.
class CopyToClipboard extends Step {
  final String text;
  const CopyToClipboard(this.text);
}

/// Emits: `paste from clipboard`.
class PasteFromClipboard extends Step {
  const PasteFromClipboard();
}

/// Emits: `set location lat, lng`. Simulator/emulator only.
class SetLocation extends Step {
  final double lat;
  final double lng;
  const SetLocation(this.lat, this.lng);
}

/// Emits: `verify external browser opened`.
class VerifyExternalBrowser extends Step {
  const VerifyExternalBrowser();
}

// ---- Biometric authentication (simulator/emulator only) ----

/// Emits: `enroll biometric`. Sets the simulator/emulator's biometric
/// enrollment state to "enrolled" so subsequent [BiometricMatch] or
/// [BiometricNoMatch] satisfy a pending Face ID / Touch ID / fingerprint
/// prompt in the app under test.
///
/// On iOS this posts the `com.apple.BiometricKit.enrollmentChanged` Darwin
/// notification via `xcrun simctl spawn booted notifyutil`. On Android the
/// fingerprint must already be enrolled in Settings; the step is a no-op
/// hint there. Skipped with a warning on physical devices.
class EnrollBiometric extends Step {
  const EnrollBiometric();
}

/// Emits: `biometric match`. Simulates a successful Face ID / Touch ID /
/// fingerprint capture, satisfying a pending biometric prompt.
///
/// iOS Simulator: posts `*_Sim.faceCapture.match` and `*_Sim.fingerTouch.match`
/// Darwin notifications so the same step works on Face ID and Touch ID
/// devices. Android emulator: `adb -s <serial> emu finger touch 1` (matches
/// the fingerprint enrolled with ID 1). Skipped on physical devices.
class BiometricMatch extends Step {
  const BiometricMatch();
}

/// Emits: `biometric no match`. Simulates a failed Face ID / Touch ID /
/// fingerprint capture so the app's "authentication failed" path can be
/// exercised.
///
/// iOS Simulator: posts `*_Sim.faceCapture.no-match` and `*_Sim.fingerTouch.no-match`.
/// Android emulator: `adb emu finger touch 9999` (an unregistered id).
/// Skipped on physical devices.
class BiometricNoMatch extends Step {
  const BiometricNoMatch();
}

// ---- Native-prompt signal API ----

/// Emits: `deliver signal "name"` or `deliver signal "name" "value"`.
///
/// Resolves a pending [awaitSignal] call in the Flutter app. Use to unblock
/// any OS-level interaction the probe cannot tap directly — permission dialogs
/// not in the widget tree, payment sheets, push notification prompts, etc.
///
/// ```dart
/// @ProbeSuite(tests: [
///   ProbeTest('push permission granted', steps: [
///     Open(),
///     DeliverSignal('push_permission'),
///     See('Notifications enabled'),
///   ]),
/// ])
/// class NotificationScreen extends StatelessWidget {}
/// ```
class DeliverSignal extends Step {
  final String name;
  final String value;
  const DeliverSignal(this.name, {this.value = 'true'});
}

// ---- Diagnostics ----

/// Emits: `take screenshot "name"`. With [of] it also saves the picture
/// cropped to that widget, `take screenshot "name" of "Logo"` (FP-242).
class TakeScreenshot extends Step {
  final String name;
  final Selector? of;
  const TakeScreenshot(this.name, {this.of});
}

/// Emits: `compare screenshot "name"` — visual regression compare.
///
/// [of] compares one widget, [against] names the baseline file and
/// [withinPercent] is the share of the picture that must be unchanged (above
/// 0, up to 100; `95` allows 5 percent to differ):
/// `compare screenshot "home" of "Logo" against "base/logo.png" within 2 percent`
/// (FP-242).
class CompareScreenshot extends Step {
  final String name;
  final Selector? of;
  final String? against;
  final double? withinPercent;
  const CompareScreenshot(this.name, {this.of, this.against, this.withinPercent});
}

/// Emits: `dump widget tree`.
class DumpWidgetTree extends Step {
  const DumpWidgetTree();
}

/// Emits: `save logs`.
class SaveLogs extends Step {
  const SaveLogs();
}

/// Emits: `pause`. Pauses execution until manually resumed.
class Pause extends Step {
  const Pause();
}

/// Emits: `log "message"`.
class Log extends Step {
  final String message;
  const Log(this.message);
}

// ---- Variables / data flow ----

/// Emits: `store "value" as varName`. Captures a value for later substitution.
class Store extends Step {
  final String value;
  final String as;
  const Store(this.value, {required this.as});
}

// ---- Assertions ----

/// State checks for [See] assertions.
enum SeeState { none, enabled, disabled, checked, focused, selected, filled, empty }

/// Emits ProbeScript assertions of the form:
///
///   see "X"
///   see exactly N "X"
///   see "X" is enabled
///   see "X" contains "Y"
///   see "X" matching "regex"
///   see #id is focused
///
/// `state`, `containing`, and `matching` are all suffixes that can coexist
/// — `See('Welcome', state: SeeState.enabled, containing: 'world')` emits
/// `see "Welcome" is enabled contains "world"`. Use the [See.id] /
/// [See.selector] factories to target by `ValueKey` or arbitrary selector
/// instead of visible text.
class See extends Step {
  final String? text;
  final String? id;
  final Selector? selector;
  final SeeState state;
  final String? containing;
  final String? matching;
  final int? exactly;
  const See(
    String this.text, {
    this.state = SeeState.none,
    this.containing,
    this.matching,
    this.exactly,
  })  : id = null,
        selector = null;

  /// Target a widget by its `ValueKey` or `Semantics.identifier`.
  const See.id(
    String this.id, {
    this.state = SeeState.none,
    this.containing,
    this.matching,
    this.exactly,
  })  : text = null,
        selector = null;

  /// Target a widget via an arbitrary [Selector] — ordinal, positional,
  /// relational, or by widget type.
  const See.selector(
    Selector this.selector, {
    this.state = SeeState.none,
    this.containing,
    this.matching,
    this.exactly,
  })  : text = null,
        id = null;
}

/// Emits negative assertions:
///
///   don't see "X"
///   don't see #id
///
/// Like [See], supports targeting by text, id, or arbitrary [Selector].
class DontSee extends Step {
  final String? text;
  final String? id;
  final Selector? selector;
  final SeeState state;
  final String? containing;
  final String? matching;
  final int? exactly;
  const DontSee(
    String this.text, {
    this.state = SeeState.none,
    this.containing,
    this.matching,
    this.exactly,
  })  : id = null,
        selector = null;

  const DontSee.id(
    String this.id, {
    this.state = SeeState.none,
    this.containing,
    this.matching,
    this.exactly,
  })  : text = null,
        selector = null;

  const DontSee.selector(
    Selector this.selector, {
    this.state = SeeState.none,
    this.containing,
    this.matching,
    this.exactly,
  })  : text = null,
        id = null;
}

// ---- Wait variants ----

/// Emits: `wait N seconds` / `wait until "X" appears` /
/// `wait for the page to load` / `wait until network is idle` /
/// `wait for animations to end`.
sealed class Wait extends Step {
  const Wait();
}

class WaitFor extends Wait {
  final double seconds;
  const WaitFor.duration(this.seconds);
}

class WaitForPageLoad extends Wait {
  const WaitForPageLoad();
}

class WaitForNetworkIdle extends Wait {
  const WaitForNetworkIdle();
}

class WaitForAnimations extends Wait {
  const WaitForAnimations();
}

/// Emits: `wait until idle` (FP-242): waits until the app has no frame,
/// animation or pending work left to do.
class WaitIdle extends Wait {
  const WaitIdle();
}

/// Wait until a target widget appears or disappears.
///
///   WaitUntil.appears('Dashboard')      → wait until "Dashboard" appears
///   WaitUntil.disappears('Loading')     → wait until "Loading" disappears
///   WaitUntil.idAppears('login_form')   → wait until #login_form appears
///   WaitUntil.idDisappears('spinner')   → wait until #spinner disappears
///
/// The id-based factories emit unquoted `#key` selectors and exercise the
/// Go parser's WaitSelector branch — more reliable than text matching
/// for ValueKey-tagged widgets.
///
/// `matching` (on the two `appears` forms) adds a regular expression the text
/// must match: `WaitUntil.appears('Order', matching: '[0-9]+')` writes
/// `wait until "Order" appears matching "[0-9]+"` (FP-242).
class WaitUntil extends Wait {
  final String target;
  final bool appears;
  final bool byId;
  final String? matching;
  const WaitUntil._(this.target, this.appears, this.byId, [this.matching]);
  const WaitUntil.appears(String target, {String? matching})
      : this._(target, true, false, matching);
  const WaitUntil.disappears(String target) : this._(target, false, false);
  const WaitUntil.idAppears(String key, {String? matching})
      : this._(key, true, true, matching);
  const WaitUntil.idDisappears(String key) : this._(key, false, true);
}

// ---- Control flow (block steps) ----

/// Emits an `if "condition" appears` block with a body and optional otherwise branch.
/// A condition that starts with `#` is a widget id and emits `if #id appears`.
///
/// Two more conditions (FP-242):
///
///   If.platform('ios', then: [...])           → if platform ios
///   If.value('<n>', AssertOp.equals, expected: '3', then: [...])
///                                             → if "<n>" equals "3"
///   If.response(SeeResponse.jsonEquals('/api/me', 'data.plan', 'pro'), then: [...])
///                                             → if response "/api/me" json "data.plan" equals "pro"
///
/// `If.value` compares text the script holds (never the screen), as
/// [AssertValue] does. `If.response` takes the [SeeResponse] that states the
/// check, and runs the branch when it holds instead of failing the test.
class If extends Step {
  final String condition;
  final List<Step> then;
  final List<Step> otherwise;
  final IfKind kind;
  final AssertOp? op;
  final String expected;
  final SeeResponse? response;
  const If(this.condition, {this.then = const [], this.otherwise = const []})
      : kind = IfKind.appears,
        op = null,
        expected = '',
        response = null;
  const If.platform(String platform,
      {this.then = const [], this.otherwise = const []})
      : condition = platform,
        kind = IfKind.platform,
        op = null,
        expected = '',
        response = null;
  const If.value(String value, AssertOp this.op,
      {this.expected = '', this.then = const [], this.otherwise = const []})
      : condition = value,
        kind = IfKind.value,
        response = null;
  const If.response(SeeResponse this.response,
      {this.then = const [], this.otherwise = const []})
      : condition = '',
        kind = IfKind.response,
        op = null,
        expected = '';
}

/// Which condition an [If] tests.
enum IfKind { appears, platform, value, response }

/// Emits a `repeat N times` block.
///
/// Two loops that run on a condition (FP-242), each with an optional cap
/// ([maxTimes], written `up to N times`):
///
///   Repeat.whileAppears('Load more', body: [...]) → repeat while "Load more" appears
///   Repeat.untilAppears('Done', maxTimes: 20, body: [...])
///                                                 → repeat until "Done" appears up to 20 times
///   Repeat.whileValue('<n>', AssertOp.notEquals, expected: '0', body: [...])
///   Repeat.untilValue(...)                        → the same on a held text
///
/// A target that starts with `#` is a widget id.
class Repeat extends Step {
  final int times;
  final List<Step> body;
  final RepeatKind kind;
  final String? target;
  final AssertOp? op;
  final String expected;
  final int? maxTimes;
  const Repeat(this.times, {this.body = const []})
      : kind = RepeatKind.counted,
        target = null,
        op = null,
        expected = '',
        maxTimes = null;
  const Repeat.whileAppears(String this.target,
      {this.maxTimes, this.body = const []})
      : times = 0,
        kind = RepeatKind.whileAppears,
        op = null,
        expected = '';
  const Repeat.untilAppears(String this.target,
      {this.maxTimes, this.body = const []})
      : times = 0,
        kind = RepeatKind.untilAppears,
        op = null,
        expected = '';
  const Repeat.whileValue(String this.target, AssertOp this.op,
      {this.expected = '', this.maxTimes, this.body = const []})
      : times = 0,
        kind = RepeatKind.whileValue;
  const Repeat.untilValue(String this.target, AssertOp this.op,
      {this.expected = '', this.maxTimes, this.body = const []})
      : times = 0,
        kind = RepeatKind.untilValue;
}

/// Which loop a [Repeat] is.
enum RepeatKind {
  counted,
  whileAppears,
  untilAppears,
  whileValue,
  untilValue
}

// ---- Dart escape hatch ----

/// Emits: `run dart:` block with raw Dart code (verbatim).
class RunDart extends Step {
  final String code;
  const RunDart(this.code);
}

// ---- HTTP ----

enum HttpMethod { get, post, put, delete, patch, head, options }

/// Emits a `when the app calls METHOD /path` mock block.
///
/// [afterSeconds] delays the answer (`respond with 200 after 3 seconds`) and
/// `Mock.networkFailure` drops the connection instead of answering
/// (`respond with network failure`). The methods patch, head and options are
/// written too (FP-242).
class Mock extends Step {
  final HttpMethod method;
  final String path;
  final int status;
  final String body;
  final int? afterSeconds;
  final bool failNetwork;
  const Mock({
    required this.method,
    required this.path,
    this.status = 200,
    this.body = '',
    this.afterSeconds,
  }) : failNetwork = false;
  const Mock.networkFailure({
    required this.method,
    required this.path,
    this.afterSeconds,
  })  : status = 200,
        body = '',
        failNetwork = true;
}

/// Emits: `call METHOD "url" with body "..."`. [headers] are written as
/// `with header "Name: value"`, one each (FP-242).
class CallHttp extends Step {
  final HttpMethod method;
  final String url;
  final String? body;
  final List<String> headers;
  const CallHttp(
      {required this.method,
      required this.url,
      this.body,
      this.headers = const []});
}

/// One stop of a [Travel] route (FP-242).
class Waypoint {
  final double lat;
  final double lng;
  const Waypoint(this.lat, this.lng);
}

/// Emits a GPS route (FP-242): `travel to`, one `lat, lng` line per waypoint
/// and, with [overSeconds], an `over N seconds` line after the block.
/// Simulator and emulator only.
class Travel extends Step {
  final List<Waypoint> waypoints;
  final double? overSeconds;
  const Travel(this.waypoints, {this.overSeconds});
}

// ---- Recipe invocation ----

/// Invokes a recipe declared via `@ProbeRecipe`. Emits the recipe name and
/// quoted arguments, e.g. `sign in "alice@example.com" "hunter2"`.
///
/// [named] adds named arguments after the positional ones, written
/// `name=value` with no space around the `=`: a string value is quoted, a
/// number is not (`RecipeStep('add item', named: {'qty': 2, 'size': 'L'})`
/// writes `add item qty=2 size="L"`). Names are ASCII letters, digits and `_`.
class RecipeStep extends Step {
  final String name;
  final List<String> args;
  final Map<String, Object> named;
  const RecipeStep(this.name, {this.args = const [], this.named = const {}});
}

// ---- Composite test steps (only valid inside ProbeCompositeTest.body) ----

/// Scopes a group of [steps] to a single device in a composite test. The
/// [alias] must match a [Device.alias] declared in the enclosing
/// `@ProbeCompositeTest.devices`.
///
/// Emits an `<alias>:` header followed by the indented step body. Multiple
/// `OnDevice` entries for the same alias accumulate, separated by [Sync]
/// barriers.
class OnDevice extends Step {
  final String alias;
  final List<Step> steps;
  const OnDevice(this.alias, {this.steps = const []});
}

/// Cross-device barrier in a composite test. All devices must reach the
/// same [Sync] label before any device proceeds past it.
///
/// Emits `sync "label"` at the composite body level.
class Sync extends Step {
  final String label;
  const Sync(this.label);
}


// ---- Modifiers and time budgets ----

/// Adds the `optional` modifier to a line step: the step is always attempted
/// and a failure becomes a warning, not a test failure.
///
/// Emits the wrapped step's line followed by ` optional`. Only the steps whose
/// grammar production accepts the modifier can be wrapped (taps, typing,
/// assertions, waits, system-dialog, AI and response steps); anything else
/// fails the build with a message that names the step.
class Optional extends Step {
  final Step step;
  const Optional(this.step);
}

/// Gives a line step its own time budget: `<step> within N seconds`. The budget
/// becomes the step's timeout and the window in which a missing target is
/// retried. A state check (`See('Save', state: SeeState.enabled)`) is retried
/// until the budget is spent.
///
/// Recipe calls, block steps and [Optional] cannot be wrapped.
class Within extends Step {
  final Step step;
  final double seconds;
  const Within(this.step, {required this.seconds});
}

/// Emits a `retry N times` block: the body re-runs on failure, up to [times]
/// attempts, and stops at the first success.
class Retry extends Step {
  final int times;
  final List<Step> body;
  const Retry(this.times, {this.body = const []});
}

// ---- Any-of alternatives ----

/// Emits: `see any of "A", "B"` — passes when any alternative is on screen.
class SeeAnyOf extends Step {
  final List<String> alternatives;
  const SeeAnyOf(this.alternatives);
}

/// Emits: `don't see any of "A", "B"` — passes when none is on screen.
class DontSeeAnyOf extends Step {
  final List<String> alternatives;
  const DontSeeAnyOf(this.alternatives);
}

/// Emits: `wait until any of "A", "B" appears`.
class WaitUntilAnyOf extends Step {
  final List<String> alternatives;
  const WaitUntilAnyOf(this.alternatives);
}

// ---- WebView steps (Android) ----
//
// Each takes exactly one of `text:` (the visible text of an element) or `css:`
// (a CSS selector), and an optional `page:` (part of the page title or URL,
// for an app with more than one page).

/// Emits: `tap "text" in webview` / `tap css:"#id" in webview "page"`.
class TapInWebView extends Step {
  final String? text;
  final String? css;
  final String? page;
  const TapInWebView({this.text, this.css, this.page})
      : assert((text == null) != (css == null),
            'TapInWebView requires exactly one of text: or css:');
}

/// Emits: `type "value" into css:"#field" in webview`.
class TypeInWebView extends Step {
  final String value;
  final String? text;
  final String? css;
  final String? page;
  const TypeInWebView(this.value, {this.text, this.css, this.page})
      : assert((text == null) != (css == null),
            'TypeInWebView requires exactly one of text: or css:');
}

/// Emits: `see "text" in webview` / `see css:".ok" in webview`.
class SeeInWebView extends Step {
  final String? text;
  final String? css;
  final String? page;
  const SeeInWebView({this.text, this.css, this.page})
      : assert((text == null) != (css == null),
            'SeeInWebView requires exactly one of text: or css:');
}

/// Emits: `don't see "text" in webview` / `don't see css:".error" in webview`.
class DontSeeInWebView extends Step {
  final String? text;
  final String? css;
  final String? page;
  const DontSeeInWebView({this.text, this.css, this.page})
      : assert((text == null) != (css == null),
            'DontSeeInWebView requires exactly one of text: or css:');
}

/// Emits: `wait until "text" appears in webview`.
class WaitUntilInWebView extends Step {
  final String? text;
  final String? css;
  final String? page;
  const WaitUntilInWebView({this.text, this.css, this.page})
      : assert((text == null) != (css == null),
            'WaitUntilInWebView requires exactly one of text: or css:');
}

/// Emits: `store text of css:"#total" in webview as total`. Reads the visible
/// text of one element into a variable. The operand is a CSS selector only.
class StoreWebViewText extends Step {
  final String css;
  final String as;
  final String? page;
  const StoreWebViewText(this.css, {required this.as, this.page});
}

// ---- Native UI (Android) ----

/// Emits: `tap native "text"`.
class TapNative extends Step {
  final String text;
  const TapNative(this.text);
}

/// Emits: `type native "text" into "target"`.
class TypeNative extends Step {
  final String text;
  final String into;
  const TypeNative(this.text, {required this.into});
}

/// Emits: `see native "text"`.
class SeeNative extends Step {
  final String text;
  const SeeNative(this.text);
}

/// Emits: `don't see native "text"`.
class DontSeeNative extends Step {
  final String text;
  const DontSeeNative(this.text);
}

// ---- System dialogs (OS-level dialogs outside the widget tree) ----
//
// Every `title:` is an optional filter: part of the dialog's title.

/// Emits: `tap "Allow" in system dialog` / `... in system dialog "Title"`.
class TapSystemDialog extends Step {
  final String text;
  final String? title;
  const TapSystemDialog(this.text, {this.title});
}

/// Emits: `type "value" into system field "Password"` and, with a [title],
/// `... in system dialog "Title"`. The value may be an environment variable
/// (`"$NAME"`) and is always masked in output.
class TypeSystemField extends Step {
  final String text;
  final String field;
  final String? title;
  const TypeSystemField(this.text, {required this.field, this.title});
}

/// Emits: `see system dialog` / `see system dialog "Title"`.
class SeeSystemDialog extends Step {
  final String? title;
  const SeeSystemDialog({this.title});
}

/// Emits: `don't see system dialog` / `don't see system dialog "Title"`.
class DontSeeSystemDialog extends Step {
  final String? title;
  const DontSeeSystemDialog({this.title});
}

/// Emits: `wait for system dialog "Title" appears` (or `disappears` when
/// [appears] is false).
class WaitSystemDialog extends Step {
  final String? title;
  final bool appears;
  const WaitSystemDialog({this.title, this.appears = true});
}

/// Emits: `dismiss system dialog` / `dismiss system dialog "Title"`.
class DismissSystemDialog extends Step {
  final String? title;
  const DismissSystemDialog({this.title});
}

/// Emits: `sign in sandbox tester`.
class SignInSandboxTester extends Step {
  const SignInSandboxTester();
}

// ---- AI-assisted steps (need an `ai:` block in probe.yaml) ----

/// Emits: `see "the checkout total looks correct" with ai`.
class SeeWithAi extends Step {
  final String text;
  const SeeWithAi(this.text);
}

/// Emits: `assert no visual defects with ai` (or `assert no defects with ai`
/// when [visual] is false).
class AssertNoDefects extends Step {
  final bool visual;
  const AssertNoDefects({this.visual = true});
}

/// Emits: `read "the 6-digit OTP code" with ai into otp`. The extracted text is
/// available to later steps as `<otp>`.
class ReadWithAi extends Step {
  final String text;
  final String into;
  const ReadWithAi(this.text, {required this.into});
}

/// Comparisons for [AssertValue].
enum AssertOp { equals, contains, notEquals, notContains, isEmpty, isNotEmpty }

/// Compares text the script holds (never the screen). Both sides expand
/// `<variable>` placeholders.
///
///   AssertValue.equals('<otp>', '123456')   → assert "<otp>" equals "123456"
///   AssertValue.contains('<plan>', 'pro')   → assert "<plan>" contains "pro"
///   AssertValue.isEmpty('<note>')           → assert "<note>" is empty
class AssertValue extends Step {
  final String value;
  final AssertOp op;
  final String expected;
  const AssertValue._(this.value, this.op, this.expected);
  const AssertValue.equals(String value, String expected)
      : this._(value, AssertOp.equals, expected);
  const AssertValue.contains(String value, String expected)
      : this._(value, AssertOp.contains, expected);
  const AssertValue.notEquals(String value, String expected)
      : this._(value, AssertOp.notEquals, expected);
  const AssertValue.notContains(String value, String expected)
      : this._(value, AssertOp.notContains, expected);
  const AssertValue.isEmpty(String value)
      : this._(value, AssertOp.isEmpty, '');
  const AssertValue.isNotEmpty(String value)
      : this._(value, AssertOp.isNotEmpty, '');
}

/// Emits: `fail "message"`. The test fails at once with the message.
class Fail extends Step {
  final String message;
  const Fail(this.message);
}

// ---- Backend responses (the app's recorded dart:io HTTP traffic) ----
//
// `path` is a path with `*` wildcards that must match the whole path
// ("/api/orders/*"), or a full URL. `method` is optional: get, post, put,
// delete, patch, head or options.

/// Emits: `wait for response GET "/api/me" status 200`. Without [status] it
/// waits for any matching exchange.
class WaitForResponse extends Step {
  final String path;
  final String? method;
  final int? status;
  const WaitForResponse(this.path, {this.method, this.status});
}

/// The check of a [SeeResponse].
enum ResponseCheck {
  status,
  belowMs,
  contains,
  jsonEquals,
  jsonExists,
  jsonType,
  contract
}

/// JSON types for [SeeResponse.jsonIsType].
enum JsonType { number, string, boolean, array, object, nullValue }

/// Asserts on the newest recorded backend response matching a reference.
///
///   SeeResponse.status('/api/me', 200)            → see response "/api/me" status 200
///   SeeResponse.belowMs('/api/pay', 2000)         → ... below 2000 ms
///   SeeResponse.contains('/api/me', 'pro')        → ... contains "pro"
///   SeeResponse.jsonEquals('/api/me', 'data.plan', 'pro')
///   SeeResponse.jsonExists('/api/me', 'data.id')
///   SeeResponse.jsonIsType('/api/orders', 'items', JsonType.array)
///   SeeResponse.matchesContract('/api/orders')    → needs contracts.openapi
class SeeResponse extends Step {
  final String path;
  final String? method;
  final ResponseCheck check;
  final int? number;
  final String? text;
  final String? jsonPath;
  final JsonType? jsonType;
  final bool not;
  const SeeResponse._(this.path, this.method, this.check,
      {this.number, this.text, this.jsonPath, this.jsonType, this.not = false});
  const SeeResponse.status(String path, int status, {String? method})
      : this._(path, method, ResponseCheck.status, number: status);
  const SeeResponse.belowMs(String path, int ms, {String? method})
      : this._(path, method, ResponseCheck.belowMs, number: ms);
  const SeeResponse.contains(String path, String text, {String? method})
      : this._(path, method, ResponseCheck.contains, text: text);
  const SeeResponse.jsonEquals(String path, String jsonPath, String value,
      {String? method})
      : this._(path, method, ResponseCheck.jsonEquals,
            jsonPath: jsonPath, text: value);
  const SeeResponse.jsonExists(String path, String jsonPath, {String? method})
      : this._(path, method, ResponseCheck.jsonExists, jsonPath: jsonPath);
  const SeeResponse.jsonIsType(String path, String jsonPath, JsonType type,
      {bool not = false, String? method})
      : this._(path, method, ResponseCheck.jsonType,
            jsonPath: jsonPath, jsonType: type, not: not);
  const SeeResponse.matchesContract(String path, {String? method})
      : this._(path, method, ResponseCheck.contract);
}

/// Emits: `store response "/api/me" json "data.plan" as plan`.
class StoreResponse extends Step {
  final String path;
  final String jsonPath;
  final String as;
  final String? method;
  const StoreResponse(this.path, this.jsonPath, {required this.as, this.method});
}

/// Emits: `see exactly 1 request GET "/api/me"` or, for [SeeRequests.none],
/// `see no requests "/api/track"`.
class SeeRequests extends Step {
  final String path;
  final String? method;
  final int count;
  const SeeRequests.exactly(this.count, this.path, {this.method});
  const SeeRequests.none(this.path, {this.method}) : count = 0;
}

/// Emits: `clear recorded requests`.
class ClearRecordedRequests extends Step {
  const ClearRecordedRequests();
}

// ---- Performance ----

/// What a [SeeMetric] checks. All limits are upper bounds.
enum Metric {
  memory,
  memoryGrowth,
  cpu,
  cpuPeak,
  slowFrames,
  frameTime,
  slowestFrame,
  dataTransferred
}

/// Units for [SeeMetric].
enum MetricUnit { mb, kb, gb, ms, percent }

/// Emits: `start measuring` / `start measuring "name"`. Opens a window that
/// records CPU, memory, frame timings and HTTP traffic until [StopMeasuring].
class StartMeasuring extends Step {
  final String? name;
  const StartMeasuring({this.name});
}

/// Emits: `stop measuring`.
class StopMeasuring extends Step {
  const StopMeasuring();
}

/// Emits: `see memory below 300 MB`, `see slow frames below 5 percent`, ...
/// Checks the open measuring window, else the last one closed.
class SeeMetric extends Step {
  final Metric metric;
  final num limit;
  final MetricUnit? unit;
  const SeeMetric(this.metric, this.limit, {this.unit});
}

// ---- Localization and device settings ----

/// Appearance for [SetAppearance] (and [SeeAppearance], light or dark only).
enum Appearance { light, dark, auto }

/// Emits: `set language "de"` (or `"pt-BR"`, `"system"`).
class SetLanguage extends Step {
  final String language;
  const SetLanguage(this.language);
}

/// Emits: `set appearance dark`.
class SetAppearance extends Step {
  final Appearance appearance;
  const SetAppearance(this.appearance);
}

/// Emits: `set airplane mode on` / `set airplane mode off`.
class SetAirplaneMode extends Step {
  final bool on;
  const SetAirplaneMode({required this.on});
}

/// Emits: `see appearance dark` (or `don't see appearance dark` when
/// [negated]). [Appearance.auto] is not a platform brightness and is refused.
class SeeAppearance extends Step {
  final Appearance appearance;
  final bool negated;
  const SeeAppearance(this.appearance, {this.negated = false});
}

// ---- Other app and device steps ----

/// Emits: `clear keychain`. iOS simulator only: resets the keychain and keeps
/// the app data.
class ClearKeychain extends Step {
  const ClearKeychain();
}

/// Emits: `background the app` / `background the app for 3 seconds`. Presses
/// Home, waits (default 1 second, at most 600) and brings the app back.
class BackgroundApp extends Step {
  final double? seconds;
  const BackgroundApp({this.seconds});
}

/// Emits: `bring the app to the foreground`. Brings the app under test to the
/// front without a restart: the process, the agent connection and the state stay.
class ForegroundApp extends Step {
  const ForegroundApp();
}

/// Emits: `add media "fixtures/photo.jpg"`.
class AddMedia extends Step {
  final String path;
  const AddMedia(this.path);
}

/// Emits: `store text of "Price" as price` — reads the text of a widget of the
/// app into a variable. Needs an agent that reports `read_text`.
class StoreText extends Step {
  final Selector selector;
  final String as;
  const StoreText(this.selector, {required this.as});
}
