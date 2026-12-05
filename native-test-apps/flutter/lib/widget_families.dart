import 'dart:async';
import 'dart:convert';

import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';

/// The screens of the widget families (docs/compat/MATRIX.md). Each family is one screen, chosen at build time with
/// `--dart-define=PROBE_FIXTURE_WIDGETS=<family>`; the default surface of the fixture is unchanged. Every element carries both a
/// `Semantics(identifier:)` and a `ValueKey` of the same name (the fixture's convention), and every state a test checks is also shown as
/// text (`Terms: on`), so a test can assert what the widget did, not only that a tap went through.
///
/// A family listed here is a screen to test against, not a claim that FlutterProbe supports it: a matrix cell is changed only by a test
/// that ran (docs/compat/README.md, rule 2).
const widgetFamilies = <String>[
  'selection',
  'textinput',
  'buttons',
  'navigation',
  'display',
  'lists',
  'dialogs',
  'progress',
  'layout',
  'gestures',
  'pickers',
  'points',
  'textmatch',
  'selectorstate',
  'keyboard',
  'keyboardscroll',
  'selectorchains',
];

/// The screen of [family], or null when there is none.
Widget? widgetFamilyScreen(String family) => switch (family) {
  'selection' => const SelectionFamilyScreen(),
  'textinput' => const TextInputFamilyScreen(),
  'buttons' => const ButtonsFamilyScreen(),
  'navigation' => const NavigationFamilyScreen(),
  'display' => const DisplayFamilyScreen(),
  'lists' => const ListsFamilyScreen(),
  'dialogs' => const DialogsFamilyScreen(),
  'progress' => const ProgressFamilyScreen(),
  'layout' => const LayoutFamilyScreen(),
  'gestures' => const GesturesFamilyScreen(),
  'pickers' => const PickersFamilyScreen(),
  'points' => const PointsFamilyScreen(),
  'textmatch' => const TextMatchFamilyScreen(),
  'selectorstate' => const SelectorStateFamilyScreen(),
  'keyboard' => const KeyboardFamilyScreen(),
  'keyboardscroll' => const KeyboardScrollFamilyScreen(),
  'selectorchains' => const SelectorChainsFamilyScreen(),
  _ => null,
};

/// A widget whose identifier is both its semantics identifier and its key: [build] gets the key to put on the widget itself, so a `#id`
/// selector finds the control and not a wrapper around it.
Widget _s(String id, Widget Function(Key key) build) =>
    Semantics(identifier: id, child: build(ValueKey(id)));

Widget _state(String id, String text) => Semantics(
  identifier: id,
  child: Text(text, key: ValueKey(id)),
);

/// Checkbox, switch, radio group, slider and the Cupertino switch. State texts: `Terms: on|off`, `Notifications: on|off`,
/// `Size: small|medium|large`, `Volume: N`, `Cupertino switch: on|off`.
class SelectionFamilyScreen extends StatefulWidget {
  const SelectionFamilyScreen({super.key});

  @override
  State<SelectionFamilyScreen> createState() => _SelectionFamilyScreenState();
}

class _SelectionFamilyScreenState extends State<SelectionFamilyScreen> {
  bool _bottomTerms = false;
  bool _terms = false;
  bool _notifications = false;
  bool _cupertino = false;
  String _size = 'small';
  double _volume = 50;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Selection controls')),
      body: ListView(
        children: [
          _s(
            'wf_checkbox',
            (k) => CheckboxListTile(
              key: k,
              title: const Text('Accept terms'),
              value: _terms,
              onChanged: (v) => setState(() => _terms = v ?? false),
            ),
          ),
          _state('wf_checkbox_state', 'Terms: ${_terms ? 'on' : 'off'}'),
          _s(
            'wf_switch',
            (k) => SwitchListTile(
              key: k,
              title: const Text('Notifications'),
              value: _notifications,
              onChanged: (v) => setState(() => _notifications = v),
            ),
          ),
          _state(
            'wf_switch_state',
            'Notifications: ${_notifications ? 'on' : 'off'}',
          ),
          RadioGroup<String>(
            groupValue: _size,
            onChanged: (v) => setState(() => _size = v ?? _size),
            child: Column(
              children: [
                for (final s in const ['small', 'medium', 'large'])
                  _s(
                    'wf_radio_$s',
                    (k) => RadioListTile<String>(
                      key: k,
                      title: Text(s[0].toUpperCase() + s.substring(1)),
                      value: s,
                    ),
                  ),
              ],
            ),
          ),
          _state('wf_radio_state', 'Size: $_size'),
          _s(
            'wf_slider',
            (k) => Slider(
              key: k,
              min: 0,
              max: 100,
              value: _volume,
              onChanged: (v) => setState(() => _volume = v),
            ),
          ),
          _state('wf_slider_state', 'Volume: ${_volume.round()}'),
          ListTile(
            title: const Text('Cupertino switch'),
            trailing: _s(
              'wf_cupertino_switch',
              (k) => CupertinoSwitch(
                key: k,
                value: _cupertino,
                onChanged: (v) => setState(() => _cupertino = v),
              ),
            ),
          ),
          _state(
            'wf_cupertino_switch_state',
            'Cupertino switch: ${_cupertino ? 'on' : 'off'}',
          ),
          // A screen height plus 600 dp of space: the list builds only what is within 250 dp of the screen, so the widget below is not built on any screen size, and a
          // test scrolls to it (docs/compat/MATRIX.md, the scroll cell).
          SizedBox(height: MediaQuery.sizeOf(context).height + 600),
          _s(
            'wf_bottom_checkbox',
            (k) => CheckboxListTile(
              key: k,
              title: const Text('Bottom terms'),
              value: _bottomTerms,
              onChanged: (v) => setState(() => _bottomTerms = v ?? false),
            ),
          ),
          _state(
            'wf_bottom_terms_state',
            'Lower terms: ${_bottomTerms ? 'on' : 'off'}',
          ),
        ],
      ),
    );
  }
}

/// A plain field, a validated form field, a password field, a multi-line field and a Cupertino field, each with a text that mirrors what
/// it holds (the password's mirror shows only its length). State texts: `Plain: <text>`, `Form: <text>`, `Form error: none|Required`,
/// `Password length: N`, `Lines: N`, `Cupertino: <text>`.
class TextInputFamilyScreen extends StatefulWidget {
  const TextInputFamilyScreen({super.key});

  @override
  State<TextInputFamilyScreen> createState() => _TextInputFamilyScreenState();
}

class _TextInputFamilyScreenState extends State<TextInputFamilyScreen> {
  String _bottomText = '';
  final _formKey = GlobalKey<FormState>();
  String _plain = '';
  String _form = '';
  String _formError = 'none';
  String _password = '';
  String _multi = '';
  String _cupertino = '';
  String _target = '';
  // A different id on every launch, so a test cannot hard-code it: it has to read it from the screen (FP-250).
  final String _generatedId =
      'ORD-${(DateTime.now().millisecondsSinceEpoch % 100000).toString().padLeft(5, '0')}';

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Text input')),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          _s(
            'wf_textfield',
            (k) => TextField(
              key: k,
              decoration: const InputDecoration(hintText: 'Plain text'),
              onChanged: (v) => setState(() => _plain = v),
            ),
          ),
          _state(
            'wf_textfield_state',
            'Plain: ${_plain.isEmpty ? '(empty)' : _plain}',
          ),
          Form(
            key: _formKey,
            child: Column(
              children: [
                _s(
                  'wf_formfield',
                  (k) => TextFormField(
                    key: k,
                    decoration: const InputDecoration(hintText: 'Form text'),
                    validator: (v) =>
                        (v == null || v.isEmpty) ? 'Required' : null,
                    onChanged: (v) => setState(() => _form = v),
                  ),
                ),
                _state(
                  'wf_formfield_state',
                  'Form: ${_form.isEmpty ? '(empty)' : _form}',
                ),
                _s(
                  'wf_validate',
                  (k) => ElevatedButton(
                    key: k,
                    onPressed: () => setState(
                      () => _formError = _formKey.currentState!.validate()
                          ? 'none'
                          : 'Required',
                    ),
                    child: const Text('Validate'),
                  ),
                ),
                _state('wf_form_error', 'Form error: $_formError'),
              ],
            ),
          ),
          _s(
            'wf_password',
            (k) => TextField(
              key: k,
              obscureText: true,
              decoration: const InputDecoration(hintText: 'Password'),
              onChanged: (v) => setState(() => _password = v),
            ),
          ),
          _state('wf_password_state', 'Password length: ${_password.length}'),
          _s(
            'wf_multiline',
            (k) => TextField(
              key: k,
              maxLines: 3,
              decoration: const InputDecoration(hintText: 'Several lines'),
              onChanged: (v) => setState(() => _multi = v),
            ),
          ),
          _state(
            'wf_multiline_state',
            'Lines: ${_multi.isEmpty ? 0 : _multi.split('\n').length}',
          ),
          _s(
            'wf_cupertino_field',
            (k) => CupertinoTextField(
              key: k,
              placeholder: 'Cupertino text',
              onChanged: (v) => setState(() => _cupertino = v),
            ),
          ),
          _state(
            'wf_cupertino_state',
            'Cupertino: ${_cupertino.isEmpty ? '(empty)' : _cupertino}',
          ),
          // FP-250: a generated id to read (store text of, copy text of) and a field to use it in (erase N characters).
          _state('wf_generated_id', _generatedId),
          _s(
            'wf_target_field',
            (k) => TextField(
              key: k,
              decoration: const InputDecoration(hintText: 'Target'),
              onChanged: (v) => setState(() => _target = v),
            ),
          ),
          _state(
            'wf_target_state',
            'Target: ${_target.isEmpty ? '(empty)' : _target}',
          ),
          // A screen height plus 600 dp of space: the list builds only what is within 250 dp of the screen, so the widget below is not built on any screen size, and a
          // test scrolls to it (docs/compat/MATRIX.md, the scroll cell).
          SizedBox(height: MediaQuery.sizeOf(context).height + 600),
          _s(
            'wf_bottom_field',
            (k) => TextField(
              key: k,
              decoration: const InputDecoration(hintText: 'Bottom field'),
              onChanged: (v) => setState(() => _bottomText = v),
            ),
          ),
          _state(
            'wf_bottom_field_state',
            'Lower field: ${_bottomText.isEmpty ? '(empty)' : _bottomText}',
          ),
        ],
      ),
    );
  }
}

/// Elevated, filled, outlined and text buttons, an icon button with a tooltip, a floating action button, a Cupertino button, a button with an icon, a disabled
/// button and one with both a tap and a long press. State texts (`Elevated: N`, ...) count the taps; labels are chosen so that no label is part of a state text.
class ButtonsFamilyScreen extends StatefulWidget {
  const ButtonsFamilyScreen({super.key});

  @override
  State<ButtonsFamilyScreen> createState() => _ButtonsFamilyScreenState();
}

class _ButtonsFamilyScreenState extends State<ButtonsFamilyScreen> {
  int _bottomTaps = 0;
  final _counts = <String, int>{
    'elevated': 0,
    'filled': 0,
    'outlined': 0,
    'text': 0,
    'icon': 0,
    'fab': 0,
    'cupertino': 0,
    'withicon': 0,
    'disabled': 0,
    'tap': 0,
    'long': 0,
  };

  void _bump(String k) => setState(() => _counts[k] = _counts[k]! + 1);

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Buttons')),
      floatingActionButton: _s(
        'wf_fab',
        (k) => FloatingActionButton(
          key: k,
          tooltip: 'Compose',
          onPressed: () => _bump('fab'),
          child: const Icon(Icons.edit),
        ),
      ),
      body: ListView(
        padding: const EdgeInsets.all(8),
        children: [
          _s(
            'wf_elevated',
            (k) => ElevatedButton(
              key: k,
              onPressed: () => _bump('elevated'),
              child: const Text('Press elevated'),
            ),
          ),
          _state('wf_elevated_state', 'Elevated: ${_counts['elevated']}'),
          _s(
            'wf_filled',
            (k) => FilledButton(
              key: k,
              onPressed: () => _bump('filled'),
              child: const Text('Press filled'),
            ),
          ),
          _state('wf_filled_state', 'Filled: ${_counts['filled']}'),
          _s(
            'wf_outlined',
            (k) => OutlinedButton(
              key: k,
              onPressed: () => _bump('outlined'),
              child: const Text('Press outlined'),
            ),
          ),
          _state('wf_outlined_state', 'Outlined: ${_counts['outlined']}'),
          _s(
            'wf_text_button',
            (k) => TextButton(
              key: k,
              onPressed: () => _bump('text'),
              child: const Text('Press text'),
            ),
          ),
          _state('wf_text_state', 'Text button: ${_counts['text']}'),
          _s(
            'wf_icon_button',
            (k) => IconButton(
              key: k,
              tooltip: 'Add item',
              icon: const Icon(Icons.add),
              onPressed: () => _bump('icon'),
            ),
          ),
          _state('wf_icon_state', 'Icon button: ${_counts['icon']}'),
          _state('wf_fab_state', 'FAB: ${_counts['fab']}'),
          _s(
            'wf_cupertino_button',
            (k) => CupertinoButton(
              key: k,
              onPressed: () => _bump('cupertino'),
              child: const Text('Press cupertino'),
            ),
          ),
          _state('wf_cupertino_state', 'Cupertino: ${_counts['cupertino']}'),
          _s(
            'wf_with_icon',
            (k) => ElevatedButton.icon(
              key: k,
              onPressed: () => _bump('withicon'),
              icon: const Icon(Icons.send),
              label: const Text('Send now'),
            ),
          ),
          _state('wf_with_icon_state', 'With icon: ${_counts['withicon']}'),
          _s(
            'wf_disabled',
            (k) => ElevatedButton(
              key: k,
              onPressed: null,
              child: const Text('Cannot press'),
            ),
          ),
          _state('wf_disabled_state', 'Disabled: ${_counts['disabled']}'),
          _s(
            'wf_long_press',
            (k) => ElevatedButton(
              key: k,
              onPressed: () => _bump('tap'),
              onLongPress: () => _bump('long'),
              child: const Text('Hold me'),
            ),
          ),
          _state(
            'wf_long_press_state',
            'Hold: tap ${_counts['tap']}, long ${_counts['long']}',
          ),
          const SizedBox(height: 80),
          // A screen height plus 600 dp of space: the list builds only what is within 250 dp of the screen, so the widget below is not built on any screen size, and a
          // test scrolls to it (docs/compat/MATRIX.md, the scroll cell).
          SizedBox(height: MediaQuery.sizeOf(context).height + 600),
          _s(
            'wf_bottom_button',
            (k) => ElevatedButton(
              key: k,
              onPressed: () => setState(() => _bottomTaps++),
              child: const Text('Bottom button'),
            ),
          ),
          _state('wf_bottom_button_state', 'Lower taps: $_bottomTaps'),
          const SizedBox(height: 80),
        ],
      ),
    );
  }
}

/// The app bar and the routes (docs/compat/NEXT.md, item 2): a `Scaffold` whose `AppBar` is titled "Inbox", with a search action (an
/// `IconButton` with the tooltip "Search"), and a button that pushes a second route titled "Message". State texts: `Queries: N` on the
/// first route, `From: Ada` on the second (no label is part of a state text: text selectors match substrings). The second route is a `MaterialPageRoute` (opaque), so the first one is under it.
class NavigationFamilyScreen extends StatefulWidget {
  const NavigationFamilyScreen({super.key});

  @override
  State<NavigationFamilyScreen> createState() => _NavigationFamilyScreenState();
}

class _NavigationFamilyScreenState extends State<NavigationFamilyScreen> {
  int _searches = 0;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: const Text('Inbox'),
        actions: [
          _s(
            'wf_search',
            (k) => IconButton(
              key: k,
              tooltip: 'Search',
              icon: const Icon(Icons.search),
              onPressed: () => setState(() => _searches++),
            ),
          ),
        ],
      ),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          _state('wf_searches', 'Queries: $_searches'),
          _s(
            'wf_open_message',
            (k) => ElevatedButton(
              key: k,
              onPressed: () => Navigator.of(context).push(
                MaterialPageRoute<void>(
                  builder: (_) => Scaffold(
                    appBar: AppBar(title: const Text('Message')),
                    body: Padding(
                      padding: const EdgeInsets.all(12),
                      child: _state('wf_message_body', 'From: Ada'),
                    ),
                  ),
                ),
              ),
              child: const Text('Open message'),
            ),
          ),
          // A screen height plus 600 dp of space: the list builds only what is within 250 dp of the screen, so the widget below is not built on any screen size, and a
          // test scrolls to it (docs/compat/MATRIX.md, the scroll cell).
          SizedBox(height: MediaQuery.sizeOf(context).height + 600),
          _s(
            'wf_open_bottom_message',
            (k) => ElevatedButton(
              key: k,
              onPressed: () => Navigator.of(context).push(
                MaterialPageRoute<void>(
                  builder: (_) => Scaffold(
                    appBar: AppBar(title: const Text('Bottom message')),
                    body: Padding(
                      padding: const EdgeInsets.all(12),
                      child: _state('wf_bottom_message_body', 'From: Grace'),
                    ),
                  ),
                ),
              ),
              child: const Text('Open bottom message'),
            ),
          ),
        ],
      ),
    );
  }
}

/// Text and display (docs/compat/NEXT.md, items 1 and 3). The text part: a plain `Text`, a one-line `Text` that is cut with an ellipsis, a
/// `Text.rich` of two spans ("Hello " and a bold "world") and a `RichText` of two spans ("Painted " and "rich text"). The part without
/// text: an `Icon` with the semantic label "Favorite", an `Image` with the semantic label "Logo" (an inline PNG through `Image.memory`, so
/// the fixture needs no asset), a `CircleAvatar` showing "AB", and a `FlutterLogo` inside a `GestureDetector` that counts taps. State
/// text: `Taps: N` (the logo taps; no state text holds "Logo", "Favorite" or "AB", so a match on those comes from the widget).
class DisplayFamilyScreen extends StatefulWidget {
  const DisplayFamilyScreen({super.key});

  /// The text of the ellipsis line: chosen to be longer than a phone screen is wide, so it is painted cut (an inference from its length on
  /// the two devices used; the agent does not report the painted width).
  static const longLine =
      'Shipping address: 1600 Amphitheatre Parkway, Mountain View, California, United States of America';

  /// A 1×1 PNG, drawn at 48×48.
  static final pixel = base64Decode(
    'iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8DwHwAFBQIAX8jx0gAAAABJRU5ErkJggg==',
  );

  @override
  State<DisplayFamilyScreen> createState() => _DisplayFamilyScreenState();
}

class _DisplayFamilyScreenState extends State<DisplayFamilyScreen> {
  int _logoTaps = 0;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Display')),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          _s('wf_text', (k) => Text('Order total: 42.00', key: k)),
          _s(
            'wf_ellipsis',
            (k) => Text(
              DisplayFamilyScreen.longLine,
              key: k,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ),
          _s(
            'wf_rich',
            (k) => Text.rich(
              key: k,
              const TextSpan(
                text: 'Hello ',
                children: [
                  TextSpan(
                    text: 'world',
                    style: TextStyle(fontWeight: FontWeight.bold),
                  ),
                ],
              ),
            ),
          ),
          _s(
            'wf_richtext',
            (k) => RichText(
              key: k,
              text: TextSpan(
                style: DefaultTextStyle.of(context).style,
                text: 'Painted ',
                children: const [TextSpan(text: 'rich text')],
              ),
            ),
          ),
          const SizedBox(height: 12),
          Row(
            children: [
              _s(
                'wf_icon',
                (k) => Icon(Icons.favorite, key: k, semanticLabel: 'Favorite'),
              ),
              const SizedBox(width: 12),
              _s(
                'wf_image',
                (k) => Image.memory(
                  DisplayFamilyScreen.pixel,
                  key: k,
                  width: 48,
                  height: 48,
                  fit: BoxFit.fill,
                  semanticLabel: 'Logo',
                ),
              ),
              const SizedBox(width: 12),
              _s(
                'wf_avatar',
                (k) => CircleAvatar(key: k, child: const Text('AB')),
              ),
              const SizedBox(width: 12),
              GestureDetector(
                onTap: () => setState(() => _logoTaps++),
                child: _s('wf_logo', (k) => FlutterLogo(key: k, size: 48)),
              ),
            ],
          ),
          _state('wf_logo_taps', 'Taps: $_logoTaps'),
          // A screen height plus 600 dp of space: the list builds only what is within 250 dp of the screen, so the widget below is not built on any screen size, and a
          // test scrolls to it (docs/compat/MATRIX.md, the scroll cell).
          SizedBox(height: MediaQuery.sizeOf(context).height + 600),
          _s(
            'wf_bottom_text',
            (k) => Text('Bottom text: end of the list', key: k),
          ),
        ],
      ),
    );
  }
}

/// Lists and scrolling (docs/compat/NEXT.md, items 4 and 5). The first screen is a `ListView.builder` of 200 rows ("Row 0" to "Row 199"), so
/// a far row is not built until the list is scrolled to it, with five buttons that push a page each: a `GridView.count` of 60 cells, a
/// `CustomScrollView` with a `SliverList` of 200 items, a `SingleChildScrollView` of 40 lines (not lazy: every line is built), and tiles
/// (`Card`s holding `ListTile`s, and a `CupertinoListTile`), and a `ListView.builder` of 100 rows inside a `Scrollbar`. Each page keeps its state text above the scrolling part, so it is on screen after
/// a scroll. State texts: `Tapped row: N|none`, `Tapped cell: N|none`, `Tapped item: N|none`, `Tapped bottom: yes|no`, `Tapped: none|Alice|Bob|Carol`,
/// `Long press: none|Alice|Bob`, `Tapped bar row: N|none`.
class ListsFamilyScreen extends StatefulWidget {
  const ListsFamilyScreen({super.key});

  @override
  State<ListsFamilyScreen> createState() => _ListsFamilyScreenState();
}

class _ListsFamilyScreenState extends State<ListsFamilyScreen> {
  String _row = 'none';

  void _open(String title, Widget body) => Navigator.of(context).push(
    MaterialPageRoute<void>(
      builder: (_) => Scaffold(
        appBar: AppBar(title: Text(title)),
        body: body,
      ),
    ),
  );

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Lists')),
      body: Column(
        children: [
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 12),
            child: _state('wf_list_state', 'Tapped row: $_row'),
          ),
          Wrap(
            spacing: 8,
            children: [
              _s(
                'wf_open_grid',
                (k) => TextButton(
                  key: k,
                  onPressed: () => _open('Grid', const _GridPage()),
                  child: const Text('Open grid'),
                ),
              ),
              _s(
                'wf_open_sliver',
                (k) => TextButton(
                  key: k,
                  onPressed: () => _open('Sliver list', const _SliverPage()),
                  child: const Text('Open sliver list'),
                ),
              ),
              _s(
                'wf_open_scrollview',
                (k) => TextButton(
                  key: k,
                  onPressed: () =>
                      _open('Scroll view', const _ScrollViewPage()),
                  child: const Text('Open scroll view'),
                ),
              ),
              _s(
                'wf_open_tiles',
                (k) => TextButton(
                  key: k,
                  onPressed: () => _open('Tiles', const _TilesPage()),
                  child: const Text('Open tiles'),
                ),
              ),
              _s(
                'wf_open_scrollbar',
                (k) => TextButton(
                  key: k,
                  onPressed: () => _open('Scrollbar', const _ScrollbarPage()),
                  child: const Text('Open scrollbar list'),
                ),
              ),
            ],
          ),
          Expanded(
            child: _s(
              'wf_list',
              (k) => ListView.builder(
                key: k,
                itemCount: 200,
                itemBuilder: (context, i) => _s(
                  'wf_row_$i',
                  (rk) => ListTile(
                    key: rk,
                    title: Text('Row $i'),
                    onTap: () => setState(() => _row = '$i'),
                  ),
                ),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// A `ListView.builder` of 100 rows ("Bar row 0" to "Bar row 99") inside a `Scrollbar` whose thumb is always shown, sharing one
/// controller. State text: `Tapped bar row: N|none`.
class _ScrollbarPage extends StatefulWidget {
  const _ScrollbarPage();

  @override
  State<_ScrollbarPage> createState() => _ScrollbarPageState();
}

class _ScrollbarPageState extends State<_ScrollbarPage> {
  final _controller = ScrollController();
  String _row = 'none';

  @override
  void dispose() {
    _controller.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        _state('wf_bar_state', 'Tapped bar row: $_row'),
        Expanded(
          child: _s(
            'wf_scrollbar',
            (k) => Scrollbar(
              key: k,
              controller: _controller,
              thumbVisibility: true,
              child: ListView.builder(
                controller: _controller,
                itemCount: 100,
                itemBuilder: (context, i) => _s(
                  'wf_bar_row_$i',
                  (rk) => ListTile(
                    key: rk,
                    title: Text('Bar row $i'),
                    onTap: () => setState(() => _row = '$i'),
                  ),
                ),
              ),
            ),
          ),
        ),
      ],
    );
  }
}

class _GridPage extends StatefulWidget {
  const _GridPage();

  @override
  State<_GridPage> createState() => _GridPageState();
}

class _GridPageState extends State<_GridPage> {
  String _cell = 'none';

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        _state('wf_grid_state', 'Tapped cell: $_cell'),
        Expanded(
          child: _s(
            'wf_grid',
            (k) => GridView.count(
              key: k,
              crossAxisCount: 3,
              children: [
                for (var i = 0; i < 60; i++)
                  _s(
                    'wf_cell_$i',
                    (ck) => InkWell(
                      key: ck,
                      onTap: () => setState(() => _cell = '$i'),
                      child: Center(child: Text('Cell $i')),
                    ),
                  ),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

class _SliverPage extends StatefulWidget {
  const _SliverPage();

  @override
  State<_SliverPage> createState() => _SliverPageState();
}

class _SliverPageState extends State<_SliverPage> {
  String _item = 'none';

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        _state('wf_sliver_state', 'Tapped item: $_item'),
        Expanded(
          child: _s(
            'wf_sliver',
            (k) => CustomScrollView(
              key: k,
              slivers: [
                const SliverToBoxAdapter(
                  child: Padding(
                    padding: EdgeInsets.all(12),
                    child: Text('Sliver header'),
                  ),
                ),
                SliverList(
                  delegate: SliverChildBuilderDelegate(
                    (context, i) => _s(
                      'wf_item_$i',
                      (ik) => ListTile(
                        key: ik,
                        title: Text('Item $i'),
                        onTap: () => setState(() => _item = '$i'),
                      ),
                    ),
                    childCount: 200,
                  ),
                ),
              ],
            ),
          ),
        ),
      ],
    );
  }
}

class _ScrollViewPage extends StatefulWidget {
  const _ScrollViewPage();

  @override
  State<_ScrollViewPage> createState() => _ScrollViewPageState();
}

class _ScrollViewPageState extends State<_ScrollViewPage> {
  bool _bottom = false;

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        _state(
          'wf_scrollview_state',
          'Tapped bottom: ${_bottom ? 'yes' : 'no'}',
        ),
        Expanded(
          child: _s(
            'wf_scrollview',
            (k) => SingleChildScrollView(
              key: k,
              child: Column(
                children: [
                  for (var i = 0; i < 40; i++)
                    Padding(
                      padding: const EdgeInsets.all(12),
                      child: Text('Line $i'),
                    ),
                  _s(
                    'wf_bottom',
                    (bk) => ElevatedButton(
                      key: bk,
                      onPressed: () => setState(() => _bottom = true),
                      child: const Text('Bottom button'),
                    ),
                  ),
                ],
              ),
            ),
          ),
        ),
      ],
    );
  }
}

class _TilesPage extends StatefulWidget {
  const _TilesPage();

  @override
  State<_TilesPage> createState() => _TilesPageState();
}

class _TilesPageState extends State<_TilesPage> {
  String _tapped = 'none';
  String _long = 'none';

  @override
  Widget build(BuildContext context) {
    return ListView(
      padding: const EdgeInsets.all(12),
      children: [
        _state('wf_tiles_tapped', 'Tapped: $_tapped'),
        _state('wf_tiles_long', 'Long press: $_long'),
        Card(
          child: _s(
            'wf_alice',
            (k) => ListTile(
              key: k,
              title: const Text('Alice'),
              subtitle: const Text('Online'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => setState(() => _tapped = 'Alice'),
              onLongPress: () => setState(() => _long = 'Alice'),
            ),
          ),
        ),
        Card(
          child: _s(
            'wf_bob',
            (k) => ListTile(
              key: k,
              title: const Text('Bob'),
              subtitle: const Text('Away'),
              trailing: const Icon(Icons.chevron_right),
              onTap: () => setState(() => _tapped = 'Bob'),
              onLongPress: () => setState(() => _long = 'Bob'),
            ),
          ),
        ),
        CupertinoListSection.insetGrouped(
          children: [
            _s(
              'wf_carol',
              (k) => CupertinoListTile(
                key: k,
                title: const Text('Carol'),
                subtitle: const Text('Busy'),
                trailing: const Icon(CupertinoIcons.chevron_right),
                onTap: () => setState(() => _tapped = 'Carol'),
              ),
            ),
          ],
        ),
      ],
    );
  }
}

/// Dialogs and sheets (docs/compat/NEXT.md, items 8 and 9): an `AlertDialog` ("Delete item?", actions "Cancel" and "Delete"), a
/// `CupertinoAlertDialog` ("Discard changes?", actions "Keep editing" and "Discard"), a `CupertinoActionSheet` ("Share", actions "Copy link" and
/// "Send", cancel button "Cancel"), a modal bottom sheet ("Option one", "Option two") and a `SnackBar` ("Saved", action "Undo", 4 seconds). A button
/// of the page opens a Cover page: a "Page button" at the exact centre of the page, a "Top button" at its top and a tall `AlertDialog` ("Tall dialog", a 240 dp body, action "Close") that
/// the page opens. The dialog is centred, so its non-interactive body spans the centre of the page whatever the screen is, and the Top button is above it: a tap on the first lands on
/// the dialog, a tap on the second on the barrier. State texts: `Dialog: none|cancelled|deleted`,
/// `Cupertino dialog: none|kept|discarded`, `Sheet: none|copy|send|cancelled`, `Bottom sheet: none|one|two`, `Snack: none|saved|undone`; on the Cover page `Page taps: N`, `Top taps: N`, `Cover dialog: none|closed`.
class DialogsFamilyScreen extends StatefulWidget {
  const DialogsFamilyScreen({super.key});

  @override
  State<DialogsFamilyScreen> createState() => _DialogsFamilyScreenState();
}

class _DialogsFamilyScreenState extends State<DialogsFamilyScreen> {
  String _dialog = 'none';
  String _cupertino = 'none';
  String _sheet = 'none';
  String _bottom = 'none';
  String _snack = 'none';

  Future<void> _openDialog() async {
    final result = await showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Delete item?'),
        content: const Text('This cannot be undone.'),
        actions: [
          _s(
            'wf_dialog_cancel',
            (k) => TextButton(
              key: k,
              onPressed: () => Navigator.of(context).pop('cancelled'),
              child: const Text('Cancel'),
            ),
          ),
          _s(
            'wf_dialog_delete',
            (k) => TextButton(
              key: k,
              onPressed: () => Navigator.of(context).pop('deleted'),
              child: const Text('Delete'),
            ),
          ),
        ],
      ),
    );
    if (mounted) setState(() => _dialog = result ?? 'none');
  }

  Future<void> _openCupertino() async {
    final result = await showCupertinoDialog<String>(
      context: context,
      builder: (context) => CupertinoAlertDialog(
        title: const Text('Discard changes?'),
        content: const Text('Your edits are lost.'),
        actions: [
          _s(
            'wf_cupertino_keep',
            (k) => CupertinoDialogAction(
              key: k,
              onPressed: () => Navigator.of(context).pop('kept'),
              child: const Text('Keep editing'),
            ),
          ),
          _s(
            'wf_cupertino_discard',
            (k) => CupertinoDialogAction(
              key: k,
              isDestructiveAction: true,
              onPressed: () => Navigator.of(context).pop('discarded'),
              child: const Text('Discard'),
            ),
          ),
        ],
      ),
    );
    if (mounted) setState(() => _cupertino = result ?? 'none');
  }

  Future<void> _openSheet() async {
    final result = await showCupertinoModalPopup<String>(
      context: context,
      builder: (context) => CupertinoActionSheet(
        title: const Text('Share'),
        actions: [
          CupertinoActionSheetAction(
            onPressed: () => Navigator.of(context).pop('copy'),
            child: const Text('Copy link'),
          ),
          CupertinoActionSheetAction(
            onPressed: () => Navigator.of(context).pop('send'),
            child: const Text('Send'),
          ),
        ],
        cancelButton: CupertinoActionSheetAction(
          onPressed: () => Navigator.of(context).pop('cancelled'),
          child: const Text('Cancel'),
        ),
      ),
    );
    if (mounted) setState(() => _sheet = result ?? 'none');
  }

  Future<void> _openBottom() async {
    final result = await showModalBottomSheet<String>(
      context: context,
      builder: (context) => Column(
        mainAxisSize: MainAxisSize.min,
        children: [
          ListTile(
            title: const Text('Option one'),
            onTap: () => Navigator.of(context).pop('one'),
          ),
          ListTile(
            title: const Text('Option two'),
            onTap: () => Navigator.of(context).pop('two'),
          ),
        ],
      ),
    );
    if (mounted) setState(() => _bottom = result ?? 'none');
  }

  void _save() {
    setState(() => _snack = 'saved');
    ScaffoldMessenger.of(context).showSnackBar(
      SnackBar(
        content: const Text('Saved'),
        duration: const Duration(seconds: 4),
        persist: false,
        action: SnackBarAction(
          label: 'Undo',
          onPressed: () => setState(() => _snack = 'undone'),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Dialogs')),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          _state('wf_dialog_state', 'Dialog: $_dialog'),
          _state('wf_cupertino_state', 'Cupertino dialog: $_cupertino'),
          _state('wf_sheet_state', 'Sheet: $_sheet'),
          _state('wf_bottom_state', 'Bottom sheet: $_bottom'),
          _state('wf_snack_state', 'Snack: $_snack'),
          _s(
            'wf_open_dialog',
            (k) => ElevatedButton(
              key: k,
              onPressed: _openDialog,
              child: const Text('Open dialog'),
            ),
          ),
          _s(
            'wf_open_cupertino',
            (k) => ElevatedButton(
              key: k,
              onPressed: _openCupertino,
              child: const Text('Open Cupertino dialog'),
            ),
          ),
          _s(
            'wf_open_sheet',
            (k) => ElevatedButton(
              key: k,
              onPressed: _openSheet,
              child: const Text('Open action sheet'),
            ),
          ),
          _s(
            'wf_open_bottom',
            (k) => ElevatedButton(
              key: k,
              onPressed: _openBottom,
              child: const Text('Open bottom sheet'),
            ),
          ),
          _s(
            'wf_save',
            (k) => ElevatedButton(
              key: k,
              onPressed: _save,
              child: const Text('Save'),
            ),
          ),
          _s(
            'wf_open_cover',
            (k) => ElevatedButton(
              key: k,
              onPressed: () => Navigator.of(context).push(
                MaterialPageRoute<void>(builder: (_) => const _CoverPage()),
              ),
              child: const Text('Open cover page'),
            ),
          ),
        ],
      ),
    );
  }
}

class _CoverPage extends StatefulWidget {
  const _CoverPage();

  @override
  State<_CoverPage> createState() => _CoverPageState();
}

class _CoverPageState extends State<_CoverPage> {
  int _pageTaps = 0;
  int _topTaps = 0;
  String _dialog = 'none';

  Future<void> _openTall() async {
    final result = await showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: const Text('Tall dialog'),
        content: const SizedBox(
          height: 240,
          child: Text(
            'A dialog with a tall body, so it covers the middle of the page.',
          ),
        ),
        actions: [
          _s(
            'wf_tall_close',
            (k) => TextButton(
              key: k,
              onPressed: () => Navigator.of(context).pop('closed'),
              child: const Text('Close'),
            ),
          ),
        ],
      ),
    );
    if (mounted) setState(() => _dialog = result ?? 'none');
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Cover')),
      body: Stack(
        children: [
          Align(
            alignment: Alignment.topCenter,
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                _s(
                  'wf_top_button',
                  (k) => ElevatedButton(
                    key: k,
                    onPressed: () => setState(() => _topTaps++),
                    child: const Text('Top button'),
                  ),
                ),
                _state('wf_top_taps', 'Top taps: $_topTaps'),
                _state('wf_page_taps', 'Page taps: $_pageTaps'),
                _state('wf_cover_state', 'Cover dialog: $_dialog'),
              ],
            ),
          ),
          Center(
            child: _s(
              'wf_page_button',
              (k) => ElevatedButton(
                key: k,
                onPressed: () => setState(() => _pageTaps++),
                child: const Text('Page button'),
              ),
            ),
          ),
          Align(
            alignment: Alignment.bottomCenter,
            child: _s(
              'wf_open_tall',
              (k) => ElevatedButton(
                key: k,
                onPressed: _openTall,
                child: const Text('Open tall dialog'),
              ),
            ),
          ),
        ],
      ),
    );
  }
}

/// Progress (docs/compat/NEXT.md, item 6): waiting for a spinner to go away. "Load" shows an indeterminate `CircularProgressIndicator`
/// (`wf_spinner`) for 3 seconds, then the text "Loaded". "Load forever" shows one (`wf_forever`) that never goes away. A
/// `LinearProgressIndicator` with a value of 0.4 (`wf_linear`) is always shown. State text: `Status: idle|loading|loaded|loading forever`.
class ProgressFamilyScreen extends StatefulWidget {
  const ProgressFamilyScreen({super.key});

  @override
  State<ProgressFamilyScreen> createState() => _ProgressFamilyScreenState();
}

class _ProgressFamilyScreenState extends State<ProgressFamilyScreen> {
  String _status = 'idle';
  Timer? _timer;

  @override
  void dispose() {
    _timer?.cancel();
    super.dispose();
  }

  void _load() {
    setState(() => _status = 'loading');
    _timer?.cancel();
    _timer = Timer(const Duration(seconds: 3), () {
      if (mounted) setState(() => _status = 'loaded');
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Progress')),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          Row(
            children: [
              _s(
                'wf_load',
                (k) => ElevatedButton(
                  key: k,
                  onPressed: _load,
                  child: const Text('Load'),
                ),
              ),
              const SizedBox(width: 8),
              _s(
                'wf_load_forever',
                (k) => ElevatedButton(
                  key: k,
                  onPressed: () => setState(() => _status = 'loading forever'),
                  child: const Text('Load forever'),
                ),
              ),
            ],
          ),
          const SizedBox(height: 12),
          if (_status == 'loading')
            _s('wf_spinner', (k) => CircularProgressIndicator(key: k)),
          if (_status == 'loading forever')
            _s('wf_forever', (k) => CircularProgressIndicator(key: k)),
          if (_status == 'loaded')
            _s('wf_loaded', (k) => Text('Loaded', key: k)),
          const SizedBox(height: 12),
          _s('wf_linear', (k) => LinearProgressIndicator(key: k, value: 0.4)),
          _state('wf_progress_state', 'Status: $_status'),
        ],
      ),
    );
  }
}

/// Layout: widgets a person cannot see or cannot tap (docs/compat/NEXT.md, item 11). Each button counts its taps in a state text, so a
/// test shows whether a tap arrived, not only that the step passed:
/// - an `Opacity(opacity: 0)` button: painted transparent, still laid out and hit-tested (`Faded: N`)
/// - a `Visibility(visible: false)` text kept in the tree (`maintainState`) and one removed from it, and an `Offstage` text
/// - an `IgnorePointer` button (`Ignored: N`) and an `AbsorbPointer` button (`Absorbed: N`)
/// - a button in a `Stack` fully covered by a `GestureDetector` that counts its own taps (`Covered: N`, `Cover: N`)
class LayoutFamilyScreen extends StatefulWidget {
  const LayoutFamilyScreen({super.key});

  @override
  State<LayoutFamilyScreen> createState() => _LayoutFamilyScreenState();
}

class _LayoutFamilyScreenState extends State<LayoutFamilyScreen> {
  final _taps = <String, int>{};

  void _count(String name) =>
      setState(() => _taps[name] = (_taps[name] ?? 0) + 1);

  Widget _button(String id, String label, String name) => _s(
    id,
    (k) => ElevatedButton(
      key: k,
      onPressed: () => _count(name),
      child: Text(label),
    ),
  );

  @override
  Widget build(BuildContext context) {
    String n(String name) => '${_taps[name] ?? 0}';
    return Scaffold(
      appBar: AppBar(title: const Text('Layout')),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          Opacity(
            opacity: 0,
            child: _button('wf_faded', 'Faded button', 'faded'),
          ),
          Visibility(
            visible: false,
            maintainState: true,
            child: _s('wf_kept', (k) => Text('Kept hidden', key: k)),
          ),
          Visibility(
            visible: false,
            child: _s('wf_gone', (k) => Text('Gone text', key: k)),
          ),
          Offstage(
            child: _s('wf_offstage', (k) => Text('Offstage text', key: k)),
          ),
          IgnorePointer(
            child: _button('wf_ignored', 'Ignored button', 'ignored'),
          ),
          AbsorbPointer(
            child: _button('wf_absorbed', 'Absorbed button', 'absorbed'),
          ),
          SizedBox(
            height: 56,
            child: Stack(
              children: [
                _button('wf_covered', 'Covered button', 'covered'),
                Positioned.fill(
                  child: _s(
                    'wf_cover',
                    (k) => GestureDetector(
                      key: k,
                      onTap: () => _count('cover'),
                      child: Container(
                        color: Colors.blueGrey,
                        alignment: Alignment.center,
                        child: const Text('Cover'),
                      ),
                    ),
                  ),
                ),
              ],
            ),
          ),
          _state(
            'wf_layout_state',
            'Faded: ${n('faded')}, Ignored: ${n('ignored')}, Absorbed: ${n('absorbed')}, Covered: ${n('covered')}, Cover: ${n('cover')}',
          ),
        ],
      ),
    );
  }
}

/// Gestures (docs/compat/NEXT.md, item 7): a text inside a gesture widget, as apps build custom buttons and rows. Each handler counts in the
/// state line: a `GestureDetector` with `onTap` ("Tap me"), an `InkWell` ("Ink me"), a `GestureDetector` with only `onDoubleTap`
/// ("Double me") and only `onLongPress` ("Hold me"), a `GestureDetector` inside another ("Nested": inner and outer counts), a detector
/// with both `onTap` and `onDoubleTap` ("Tap or double"), and a detector inside a `Semantics` wrapper that carries the key ("Key on
/// wrapper", the structure that taps by id were reported to miss on physical devices).
class GesturesFamilyScreen extends StatefulWidget {
  const GesturesFamilyScreen({super.key});

  @override
  State<GesturesFamilyScreen> createState() => _GesturesFamilyScreenState();
}

class _GesturesFamilyScreenState extends State<GesturesFamilyScreen> {
  final _n = <String, int>{};

  void _c(String k) => setState(() => _n[k] = (_n[k] ?? 0) + 1);
  String _v(String k) => '${_n[k] ?? 0}';

  Widget _label(String text) => Padding(
    padding: const EdgeInsets.symmetric(vertical: 14, horizontal: 12),
    child: Text(text),
  );

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Gestures')),
      body: ListView(
        children: [
          _s(
            'wf_g_tap',
            (k) => GestureDetector(
              key: k,
              onTap: () => _c('tap'),
              child: _label('Tap me'),
            ),
          ),
          _s(
            'wf_g_ink',
            (k) => InkWell(
              key: k,
              onTap: () => _c('ink'),
              child: _label('Ink me'),
            ),
          ),
          _s(
            'wf_g_double',
            (k) => GestureDetector(
              key: k,
              onDoubleTap: () => _c('double'),
              child: _label('Double me'),
            ),
          ),
          _s(
            'wf_g_hold',
            (k) => GestureDetector(
              key: k,
              onLongPress: () => _c('hold'),
              child: _label('Hold me'),
            ),
          ),
          _s(
            'wf_g_outer',
            (k) => GestureDetector(
              key: k,
              onTap: () => _c('outer'),
              child: Padding(
                padding: const EdgeInsets.all(8),
                child: _s(
                  'wf_g_inner',
                  (ik) => GestureDetector(
                    key: ik,
                    onTap: () => _c('inner'),
                    child: _label('Nested'),
                  ),
                ),
              ),
            ),
          ),
          _s(
            'wf_g_both',
            (k) => GestureDetector(
              key: k,
              onTap: () => _c('single'),
              onDoubleTap: () => _c('twice'),
              child: _label('Tap or double'),
            ),
          ),
          Semantics(
            identifier: 'wf_g_wrapper',
            key: const ValueKey('wf_g_wrapper'),
            child: GestureDetector(
              onTap: () => _c('wrapper'),
              child: _label('Key on wrapper'),
            ),
          ),
          _state(
            'wf_g_state',
            'Tap: ${_v('tap')}, Ink: ${_v('ink')}, Double: ${_v('double')}, Hold: ${_v('hold')}, Outer: ${_v('outer')}, '
                'Inner: ${_v('inner')}, Single: ${_v('single')}, Twice: ${_v('twice')}, Wrapper: ${_v('wrapper')}',
          ),
        ],
      ),
    );
  }
}

/// A DropdownButton (open, an item, a disabled one) and two PopupMenuButtons (one with a text child, one with the default icon and a
/// tooltip). Both open their items in a route over the screen. State texts: `Color: none|Red|Green|Blue`, `Action: none|Cut|Copy|Paste`,
/// `Icon menu: none|Rename|Delete`.
class PickersFamilyScreen extends StatefulWidget {
  const PickersFamilyScreen({super.key});

  @override
  State<PickersFamilyScreen> createState() => _PickersFamilyScreenState();
}

class _PickersFamilyScreenState extends State<PickersFamilyScreen> {
  String? _color;
  int _itemTaps = 0;
  String _action = 'none';
  String _iconMenu = 'none';

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: const Text('Pickers')),
      body: ListView(
        padding: const EdgeInsets.all(12),
        children: [
          _s(
            'wf_dropdown',
            (k) => DropdownButton<String>(
              key: k,
              hint: const Text('Pick a color'),
              value: _color,
              items: [
                for (final c in const ['Red', 'Green', 'Blue'])
                  // onTap counts every tap on a menu item, also on the one that is already chosen (onChanged does not run for it).
                  DropdownMenuItem(
                    value: c,
                    onTap: () => setState(() => _itemTaps++),
                    child: Text(c),
                  ),
              ],
              onChanged: (v) => setState(() => _color = v),
            ),
          ),
          _state('wf_dropdown_state', 'Color: ${_color ?? 'none'}'),
          _state('wf_item_taps_state', 'Item taps: $_itemTaps'),
          // Disabled (onChanged: null), the id on the control and the id on a wrapper only (issue #860 is about a wrapper hiding the control).
          _s(
            'wf_dropdown_off',
            (k) => DropdownButton<String>(
              key: k,
              value: 'Locked',
              items: const [
                DropdownMenuItem(value: 'Locked', child: Text('Locked')),
                DropdownMenuItem(value: 'Spare', child: Text('Spare')),
              ],
              onChanged: null,
            ),
          ),
          Semantics(
            identifier: 'wf_dropdown_off_w',
            child: KeyedSubtree(
              key: const ValueKey('wf_dropdown_off_w'),
              child: DropdownButton<String>(
                value: 'Pinned',
                items: const [
                  DropdownMenuItem(value: 'Pinned', child: Text('Pinned')),
                  DropdownMenuItem(value: 'Extra', child: Text('Extra')),
                ],
                onChanged: null,
              ),
            ),
          ),
          _s(
            'wf_popup',
            (k) => PopupMenuButton<String>(
              key: k,
              onSelected: (v) => setState(() => _action = v),
              itemBuilder: (context) => const [
                PopupMenuItem(value: 'Cut', child: Text('Cut')),
                PopupMenuItem(value: 'Copy', child: Text('Copy')),
                PopupMenuItem(value: 'Paste', child: Text('Paste')),
              ],
              child: const Padding(
                padding: EdgeInsets.all(12),
                child: Text('Actions'),
              ),
            ),
          ),
          _state('wf_popup_state', 'Action: $_action'),
          _s(
            'wf_popup_off',
            (k) => PopupMenuButton<String>(
              key: k,
              enabled: false,
              itemBuilder: (context) => const [
                PopupMenuItem(value: 'Never', child: Text('Never shown')),
              ],
              child: const Padding(
                padding: EdgeInsets.all(12),
                child: Text('Disabled menu'),
              ),
            ),
          ),
          _s(
            'wf_popup_icon',
            (k) => PopupMenuButton<String>(
              key: k,
              tooltip: 'More options',
              onSelected: (v) => setState(() => _iconMenu = v),
              itemBuilder: (context) => const [
                PopupMenuItem(value: 'Rename', child: Text('Rename')),
                PopupMenuItem(value: 'Delete', child: Text('Delete')),
              ],
            ),
          ),
          _state('wf_icon_menu_state', 'Icon menu: $_iconMenu'),
        ],
      ),
    );
  }
}

/// Point input (FP-169, FP-249): a screen that records where each pointer went down and came up, so a test can check that `tap at 25%,40%`
/// landed where it was asked to. The whole screen is one `Listener` (it logs the position as a share of the view and in logical pixels), a
/// 300 x 200 "Map" box inside it has a `Listener` of its own (it logs the position as a share of the box), and a `Dismissible` sits in a band
/// from 70% to 80% of the screen's height, so `swipe from 90%,75% to 10%,75%` dismisses it. State texts: `Down: 25.0%,40.0% (103,320 px)`,
/// `Up: ...`, `Downs: N`, `Min gap: N ms`, `Hold: N ms`, `Map down: 80.0%,20.0%`, `Swipe: 90.0%,75.0% to 10.0%,75.0%`, `Dismissed: no|yes`.
/// Each percent has one decimal, which on a 400 dp wide screen is 0.4 dp: finer than the 2 px a point step has to hit.
class PointsFamilyScreen extends StatefulWidget {
  const PointsFamilyScreen({super.key});

  @override
  State<PointsFamilyScreen> createState() => _PointsFamilyScreenState();
}

class _PointsFamilyScreenState extends State<PointsFamilyScreen> {
  static const _mapSize = Size(300, 200);
  Offset? _down;
  Offset? _up;
  Offset? _mapDown;
  Size _view = Size.zero;
  int _downs = 0;
  int? _minGapMs;
  int? _holdMs;
  DateTime? _lastDown;
  Offset? _swipeFrom;
  Offset? _swipeTo;
  bool _dismissed = false;

  static String _pct(Offset o, Size size) =>
      '${(o.dx / size.width * 100).toStringAsFixed(1)}%,${(o.dy / size.height * 100).toStringAsFixed(1)}%';

  static String _px(Offset o) => '${o.dx.round()},${o.dy.round()}';

  void _onDown(PointerDownEvent e) {
    final now = DateTime.now();
    setState(() {
      _down = e.position;
      _up = null;
      _swipeFrom = e.position;
      _downs++;
      final last = _lastDown;
      if (last != null) {
        final gap = now.difference(last).inMilliseconds;
        if (gap < 3000) _minGapMs = _minGapMs == null ? gap : (gap < _minGapMs! ? gap : _minGapMs);
      }
      _lastDown = now;
    });
  }

  void _onUp(PointerUpEvent e) {
    final at = _lastDown;
    setState(() {
      _up = e.position;
      _swipeTo = e.position;
      if (at != null) _holdMs = DateTime.now().difference(at).inMilliseconds;
    });
  }

  @override
  Widget build(BuildContext context) {
    _view = MediaQuery.of(context).size;
    final down = _down;
    final up = _up;
    final mapDown = _mapDown;
    final from = _swipeFrom;
    final to = _swipeTo;
    return Scaffold(
      body: Listener(
        key: const ValueKey('wf_pt_screen'),
        behavior: HitTestBehavior.translucent,
        onPointerDown: _onDown,
        onPointerUp: _onUp,
        child: Stack(
          children: [
            Positioned(
              left: 8,
              top: 40,
              right: 8,
              child: IgnorePointer(
                child: Column(
                  crossAxisAlignment: CrossAxisAlignment.start,
                  children: [
                    _state('wf_pt_down', 'Down: ${down == null ? 'none' : '${_pct(down, _view)} (${_px(down)} px)'}'),
                    _state('wf_pt_up', 'Up: ${up == null ? 'none' : '${_pct(up, _view)} (${_px(up)} px)'}'),
                    _state('wf_pt_downs', 'Downs: $_downs'),
                    _state('wf_pt_gap', 'Min gap: ${_minGapMs ?? 'none'} ms'),
                    _state('wf_pt_hold', 'Hold: ${_holdMs ?? 'none'} ms'),
                    _state('wf_pt_map', 'Map down: ${mapDown == null ? 'none' : _pct(mapDown, _mapSize)}'),
                    _state(
                      'wf_pt_swipe',
                      'Swipe: ${from == null || to == null || _downs == 0 ? 'none' : '${_pct(from, _view)} to ${_pct(to, _view)}'}',
                    ),
                    _state('wf_pt_dismissed', 'Dismissed: ${_dismissed ? 'yes' : 'no'}'),
                  ],
                ),
              ),
            ),
            Positioned(
              left: (_view.width - _mapSize.width) / 2,
              top: _view.height * 0.38,
              width: _mapSize.width,
              height: _mapSize.height,
              child: Semantics(
                identifier: 'wf_pt_mapbox',
                child: Listener(
                  key: const ValueKey('wf_pt_mapbox'),
                  behavior: HitTestBehavior.opaque,
                  onPointerDown: (e) => setState(() => _mapDown = e.localPosition),
                  child: Container(
                    color: Colors.teal.shade100,
                    alignment: Alignment.center,
                    child: const Text('Map'),
                  ),
                ),
              ),
            ),
            if (!_dismissed)
              Positioned(
                left: 0,
                right: 0,
                top: _view.height * 0.70,
                height: _view.height * 0.10,
                child: Dismissible(
                  key: const ValueKey('wf_pt_dismiss'),
                  direction: DismissDirection.horizontal,
                  onDismissed: (_) => setState(() => _dismissed = true),
                  child: Container(
                    color: Colors.amber.shade200,
                    alignment: Alignment.center,
                    child: const Text('Dismiss me'),
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }
}

/// Texts that are part of one another, for the text match modes (FP-258): a plain `tap "Item 1"` also finds "Item 10", `exact` and `regex` do
/// not. Every row shows what was tapped as `Tapped: <text>`.
class TextMatchFamilyScreen extends StatefulWidget {
  const TextMatchFamilyScreen({super.key});

  @override
  State<TextMatchFamilyScreen> createState() => _TextMatchFamilyScreenState();
}

class _TextMatchFamilyScreenState extends State<TextMatchFamilyScreen> {
  static const rows = ['Item 1', 'Item 2', 'Item 10', 'My Item 3', 'Order #42', 'Order #4a'];
  String _tapped = 'none';

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Text match')),
    body: ListView(
      children: [
        for (final row in rows)
          InkWell(
            key: ValueKey('wf_match_${row.replaceAll(RegExp(r'[^A-Za-z0-9]+'), '_').toLowerCase()}'),
            onTap: () => setState(() => _tapped = row),
            child: Padding(padding: const EdgeInsets.all(16), child: Text(row)),
          ),
        _state('wf_match_tapped', 'Tapped: $_tapped'),
      ],
    ),
  );
}

/// Duplicate labels told apart by state (FP-259): two "Save" buttons (the disabled one first in the tree), two "Agree" checkboxes (one checked),
/// two "Tab" choice chips (one selected) and two text fields (one filled, one empty). Every action shows what it did as `Tapped: <what>`.
class SelectorStateFamilyScreen extends StatefulWidget {
  const SelectorStateFamilyScreen({super.key});

  @override
  State<SelectorStateFamilyScreen> createState() => _SelectorStateFamilyScreenState();
}

class _SelectorStateFamilyScreenState extends State<SelectorStateFamilyScreen> {
  String _tapped = 'none';
  bool _agreeA = true;
  bool _agreeB = false;
  final _filled = TextEditingController(text: 'hello');
  final _blank = TextEditingController();

  @override
  void dispose() {
    _filled.dispose();
    _blank.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Selector state')),
    body: ListView(
      children: [
        const ElevatedButton(key: ValueKey('wf_state_save_off'), onPressed: null, child: Text('Save')),
        ElevatedButton(
          key: const ValueKey('wf_state_save_on'),
          onPressed: () => setState(() => _tapped = 'Save'),
          child: const Text('Save'),
        ),
        CheckboxListTile(
          key: const ValueKey('wf_state_agree_a'),
          title: const Text('Agree'),
          value: _agreeA,
          onChanged: (v) => setState(() => _agreeA = v!),
        ),
        CheckboxListTile(
          key: const ValueKey('wf_state_agree_b'),
          title: const Text('Agree'),
          value: _agreeB,
          onChanged: (v) => setState(() => _agreeB = v!),
        ),
        Wrap(
          children: [
            ChoiceChip(
              key: const ValueKey('wf_state_tab_on'),
              label: const Text('Tab'),
              selected: true,
              onSelected: (_) => setState(() => _tapped = 'Tab selected'),
            ),
            ChoiceChip(
              key: const ValueKey('wf_state_tab_off'),
              label: const Text('Tab'),
              selected: false,
              onSelected: (_) => setState(() => _tapped = 'Tab unselected'),
            ),
          ],
        ),
        TextField(key: const ValueKey('wf_state_field_filled'), controller: _filled),
        TextField(key: const ValueKey('wf_state_field_blank'), controller: _blank),
        _state('wf_state_tapped', 'Tapped: $_tapped'),
        _state('wf_state_agree', 'Agree: ${_agreeA ? 'on' : 'off'}/${_agreeB ? 'on' : 'off'}'),
      ],
    ),
  );
}

/// Controls under the on-screen keyboard (FP-277). The screen does not resize for the keyboard (`resizeToAvoidBottomInset: false`), so
/// when the email field at the top has focus the keyboard covers the controls at the bottom of the screen: a sign-in button that counts
/// its taps, a long-press target, a double-tap target and a notes field. Every one still hit-tests in Flutter (the keyboard is a native
/// overlay), which is what the agent used to take for a reachable control. State texts: `Signed in: N`, `Held: N`, `Doubled: N`,
/// `Notes: <text>`, `Email: <text>`.
class KeyboardFamilyScreen extends StatefulWidget {
  const KeyboardFamilyScreen({super.key});

  @override
  State<KeyboardFamilyScreen> createState() => _KeyboardFamilyScreenState();
}

class _KeyboardFamilyScreenState extends State<KeyboardFamilyScreen> {
  int _signedIn = 0;
  int _held = 0;
  int _doubled = 0;
  String _notes = '';
  String _email = '';

  @override
  Widget build(BuildContext context) => Scaffold(
    resizeToAvoidBottomInset: false,
    appBar: AppBar(title: const Text('Keyboard cover')),
    body: Stack(
      children: [
        Positioned(
          left: 16,
          right: 16,
          top: 16,
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              _s(
                'wf_kb_email',
                (k) => TextField(
                  key: k,
                  decoration: const InputDecoration(hintText: 'Email'),
                  onChanged: (v) => setState(() => _email = v),
                ),
              ),
              const SizedBox(height: 12),
              _state('wf_kb_email_state', 'Email: $_email'),
              _state('wf_kb_signin_state', 'Signed in: $_signedIn'),
              _state('wf_kb_held_state', 'Held: $_held'),
              _state('wf_kb_doubled_state', 'Doubled: $_doubled'),
              _state('wf_kb_notes_state', 'Notes: $_notes'),
            ],
          ),
        ),
        Positioned(
          left: 16,
          right: 16,
          bottom: 20,
          child: _s(
            'wf_kb_signin',
            (k) => ElevatedButton(
              key: k,
              onPressed: () => setState(() => _signedIn++),
              child: const Text('Sign in'),
            ),
          ),
        ),
        Positioned(
          left: 16,
          right: 16,
          bottom: 84,
          child: _s(
            'wf_kb_hold',
            (k) => GestureDetector(
              key: k,
              behavior: HitTestBehavior.opaque,
              onLongPress: () => setState(() => _held++),
              child: const SizedBox(
                height: 48,
                child: Center(child: Text('Hold me')),
              ),
            ),
          ),
        ),
        Positioned(
          left: 16,
          right: 16,
          bottom: 148,
          child: _s(
            'wf_kb_double',
            (k) => GestureDetector(
              key: k,
              behavior: HitTestBehavior.opaque,
              onDoubleTap: () => setState(() => _doubled++),
              child: const SizedBox(
                height: 48,
                child: Center(child: Text('Double me')),
              ),
            ),
          ),
        ),
        Positioned(
          left: 16,
          right: 16,
          bottom: 212,
          child: _s(
            'wf_kb_notes',
            (k) => TextField(
              key: k,
              decoration: const InputDecoration(hintText: 'Notes'),
              onChanged: (v) => setState(() => _notes = v),
            ),
          ),
        ),
      ],
    ),
  );
}

/// Selectors with several scopes (FP-241). Two lists hold a row with the same key (`wf_chain_row`) and a Buy button each, and a third Buy sits outside any
/// list; three cards hold Alpha and Beta, only Alpha, only Beta; three items have the keys `wf_chain_item_1`..`3`. Every action shows what it did as
/// `Tapped: <what>`.
class SelectorChainsFamilyScreen extends StatefulWidget {
  const SelectorChainsFamilyScreen({super.key});

  @override
  State<SelectorChainsFamilyScreen> createState() => _SelectorChainsFamilyScreenState();
}

class _SelectorChainsFamilyScreenState extends State<SelectorChainsFamilyScreen> {
  String _tapped = 'none';

  void _tap(String what) => setState(() => _tapped = what);

  Widget _list(String id, String name) => Column(
    key: ValueKey(id),
    children: [
      Text('List $name'),
      Column(
        key: const ValueKey('wf_chain_row'),
        children: [
          const Text('Row'),
          TextButton(onPressed: () => _tap('Buy $name'), child: const Text('Buy')),
        ],
      ),
    ],
  );

  Widget _card(String id, String what, List<String> texts) => GestureDetector(
    key: ValueKey(id),
    onTap: () => _tap(what),
    child: Card(
      child: Padding(
        padding: const EdgeInsets.all(8),
        child: Row(children: [for (final t in texts) Padding(padding: const EdgeInsets.only(right: 12), child: Text(t))]),
      ),
    ),
  );

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Selector chains')),
    body: ListView(
      children: [
        _list('wf_chain_list_a', 'A'),
        _list('wf_chain_list_b', 'B'),
        TextButton(onPressed: () => _tap('Buy loose'), child: const Text('Buy')),
        _card('wf_chain_card_both', 'Card both', const ['Alpha', 'Beta']),
        _card('wf_chain_card_alpha', 'Card alpha', const ['Alpha']),
        _card('wf_chain_card_beta', 'Card beta', const ['Beta']),
        for (final n in [1, 2, 3])
          ElevatedButton(key: ValueKey('wf_chain_item_$n'), onPressed: () => _tap('Item $n'), child: Text('Item number $n')),
        _state('wf_chain_tapped', 'Tapped: $_tapped'),
      ],
    ),
  );
}

/// A sign-in button below the visible edge once the keyboard is up (FP-277, the second case). The screen resizes for the keyboard and the
/// form is a scroll view with a tall gap after the email field, so with the keyboard open the button is past the bottom of the visible
/// area, inside the scroll view and reachable only by scrolling. State texts: `Signed in: N`, `Email: <text>`.
class KeyboardScrollFamilyScreen extends StatefulWidget {
  const KeyboardScrollFamilyScreen({super.key});

  @override
  State<KeyboardScrollFamilyScreen> createState() =>
      _KeyboardScrollFamilyScreenState();
}

class _KeyboardScrollFamilyScreenState
    extends State<KeyboardScrollFamilyScreen> {
  int _signedIn = 0;
  String _email = '';

  @override
  Widget build(BuildContext context) => Scaffold(
    appBar: AppBar(title: const Text('Keyboard scroll')),
    body: SingleChildScrollView(
      padding: const EdgeInsets.all(16),
      child: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          _s(
            'wf_kbs_email',
            (k) => TextField(
              key: k,
              decoration: const InputDecoration(hintText: 'Email'),
              onChanged: (v) => setState(() => _email = v),
            ),
          ),
          _state('wf_kbs_email_state', 'Email: $_email'),
          _state('wf_kbs_signin_state', 'Signed in: $_signedIn'),
          const SizedBox(height: 460),
          _s(
            'wf_kbs_signin',
            (k) => SizedBox(
              width: double.infinity,
              child: ElevatedButton(
                key: k,
                onPressed: () => setState(() => _signedIn++),
                child: const Text('Sign in'),
              ),
            ),
          ),
        ],
      ),
    ),
  );
}
