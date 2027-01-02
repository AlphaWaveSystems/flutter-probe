import 'package:flutter/cupertino.dart';
import 'package:flutter/material.dart';
import 'package:flutter/services.dart'
    show LengthLimitingTextInputFormatter, TextInputFormatter;

import 'protocol.dart';

// FP-326: what a form field says about itself, for the field checks (`see #email has error "..."`, `has hint`, `has max length 20`, `store error of`).
//
// A selector can land on the field itself, on the EditableText inside it, or on a Text that the field's decoration shows (its label, hint or error). All
// three describe the same field, so the match is first resolved to the field's input widget ([resolveField]) and then read ([readField]).
//
// What is read is the state of the widgets, not pixels: a FormField that has an error but whose builder does not show it still reports that error (it
// is the form's state). A property that a kind of widget cannot have is `unsupported`, which is a different answer from `null` ("has none"): a check
// for "has no error" must never pass on a widget that has no error to read.

/// The properties of a field the RPC answers about, in the order of the answer. `supports` is a subset of these.
const List<String> probeFieldProperties = [
  'error',
  'hint',
  'label',
  'helper',
  'counter',
  'maxLength',
  'enabled',
  'checked',
  'value',
];

/// How many input widgets a resolution counted; [ProbeFieldResolution.inputs] holds at most two (one is enough to know the match is ambiguous).
class ProbeFieldResolution {
  ProbeFieldResolution(this.input, this.count);
  final Element? input;
  final int count;
}

/// The widgets that are the input of a field.
bool probeIsFieldInput(Widget w) =>
    w is TextField ||
    w is CupertinoTextField ||
    w is Checkbox ||
    w is CheckboxListTile ||
    w is CupertinoCheckbox ||
    w is Switch ||
    w is SwitchListTile ||
    w is CupertinoSwitch ||
    w is Radio ||
    w is RadioListTile ||
    w is CupertinoRadio ||
    w is DropdownButtonFormField;

/// An element that is a field: an input widget, or a FormField that holds no input (its builder draws something of its own, so the FormField is the field).
bool _isField(Element e) =>
    probeIsFieldInput(e.widget) ||
    (e.widget is FormField && _inputsBelow(e) == 0);

/// A boundary that the upward search does not cross: a field above a scrollable or a route is not the field of what is inside them.
bool _isBoundary(Widget w) => w is Scrollable || w is Navigator || w is Overlay;

const int _maxClimb = 40;

/// Resolves the element a selector matched to the input widget of one field.
///
///  1. The match itself is an input: that is the field.
///  2. A match inside an input (the EditableText a TextField builds, or a Text of its decoration or title) climbs to the first input above it, and
///     stops at a scrollable, a navigator or an overlay. A Text next to a field, or in a Card that holds one, has no input above it and is not a field.
///  3. Any other match (a keyed Card or Column) is searched downwards: exactly one field below it is that field, several are an error. A Text has no
///     field below it, so a Text that no field holds is not a field.
///
/// A match that is no field answers with `input == null` and `count == 0`; several fields below it answer with `count > 1`.
ProbeFieldResolution resolveField(Element match) {
  if (_isField(match)) return ProbeFieldResolution(match, 1);
  Element? above;
  var depth = 0;
  match.visitAncestorElements((a) {
    if (_isField(a)) {
      above = a;
      return false;
    }
    if (_isBoundary(a.widget)) return false;
    return ++depth < _maxClimb;
  });
  if (above != null) return ProbeFieldResolution(above, 1);
  Element? first;
  var count = 0;
  void visit(Element c) {
    if (_isField(c)) {
      count++;
      first ??= c;
      return; // what a field builds is its own business: a TextField holds no second field
    }
    c.visitChildren(visit);
  }

  match.visitChildren(visit);
  return ProbeFieldResolution(count == 1 ? first : null, count);
}

String _kindOf(Widget w) {
  if (w is TextField) return 'text_field';
  if (w is CupertinoTextField) return 'cupertino_text_field';
  if (w is Checkbox || w is CheckboxListTile || w is CupertinoCheckbox)
    return 'checkbox';
  if (w is Switch || w is SwitchListTile || w is CupertinoSwitch)
    return 'switch';
  if (w is Radio || w is RadioListTile || w is CupertinoRadio) return 'radio';
  if (w is DropdownButtonFormField) return 'dropdown';
  return 'form_field';
}

/// A field that draws a decoration of its own. A control inside it (a Checkbox in the suffixIcon of a TextFormField) is part of that decoration, not a
/// control of the FormField around the field, so the search for a control's FormField does not climb past it.
bool _ownsDecoration(Widget w) =>
    w is TextField || w is CupertinoTextField || w is DropdownButtonFormField;

/// The nearest FormField above [input] (or the input itself when it is one), unless the climb first meets a boundary, another field that draws its own
/// decoration, or its 40-level limit. Null when there is none.
Element? _formFieldOf(Element input) {
  if (input.widget is FormField) return input;
  Element? found;
  var depth = 0;
  input.visitAncestorElements((a) {
    // Before the FormField test: a DropdownButtonFormField is both, and a control in its decoration is not its control either.
    if (_ownsDecoration(a.widget)) return false;
    if (a.widget is FormField) {
      found = a;
      return false;
    }
    if (_isBoundary(a.widget)) return false;
    return ++depth < _maxClimb;
  });
  return found;
}

/// How many field inputs sit at or below [e], counting no further than two.
int _inputsBelow(Element e) {
  var n = 0;
  void visit(Element c) {
    if (n > 1) return;
    if (probeIsFieldInput(c.widget)) {
      n++;
      return;
    }
    c.visitChildren(visit);
  }

  if (probeIsFieldInput(e.widget)) return 1;
  e.visitChildren(visit);
  return n;
}

FormFieldState<dynamic>? _stateOf(Element formField) {
  if (formField is StatefulElement && formField.state is FormFieldState)
    return formField.state as FormFieldState<dynamic>;
  return null;
}

InputDecorator? _decoratorBelow(Element input) {
  InputDecorator? found;
  void visit(Element c) {
    if (found != null) return;
    if (c.widget is InputDecorator) {
      found = c.widget as InputDecorator;
      return;
    }
    c.visitChildren(visit);
  }

  input.visitChildren(visit);
  return found;
}

/// Every EditableText at or below [input], as elements (the secrecy rule needs the element, to find the key of the field around it).
List<Element> _editablesBelow(Element input) {
  final found = <Element>[];
  void visit(Element c) {
    if (c.widget is EditableText) {
      found.add(c);
      return;
    }
    c.visitChildren(visit);
  }

  visit(input);
  return found;
}

/// The plain text of a widget that is a Text (a Text.rich reads as its plain text), or null for any other widget.
String? _textOfWidget(Widget? w) {
  w = _unwrap(w);
  if (w is Text) return w.data ?? w.textSpan?.toPlainText();
  return null;
}

/// The framework wraps the counter that buildCounter returns in a Semantics: that wrapper says nothing, so the widget inside it is the one that counts.
Widget? _unwrap(Widget? w) {
  while (w is Semantics && w.child != null) {
    w = w.child;
  }
  return w;
}

/// A member that a Flutter version may not have (the widget forms of the decoration's hint, label and helper, the isError flag of a checkbox): read through
/// `dynamic`, so a Flutter that lacks it reads as null and this file still compiles on the oldest Flutter the agent supports.
T? _member<T>(T? Function() read) {
  try {
    return read();
  } on NoSuchMethodError {
    return null;
  }
}

/// The seam for the test that proves a missing InputDecorator is a loud failure and not a row of nulls. It is the search for the decorator that the
/// framework builds under a TextField or a DropdownButtonFormField, and nothing sets it in the agent.
@visibleForTesting
InputDecorator? Function(Element input) probeFindDecorator =
    (input) => _decoratorBelow(input);

/// What [readField] needs from the executor, which owns the reader of the checked state.
typedef ProbeBoolReader = bool? Function(Element e);

/// True for the element of an EditableText whose value must not be read: `ProbeFinder.isSecretEditable`, the one rule every reader of a value uses
/// (obscured now, or at an earlier read, by its controller or by the key of its field).
typedef ProbeSecretReader = bool Function(Element editable);

/// The secrecy of a field as a whole (`ProbeFinder.isSecretField`): called with `obscuredNow: true` it remembers the field, by its element and its
/// key; it answers whether the field is remembered. A field whose builder no longer builds the obscured EditableText is still secret.
typedef ProbeFieldSecretReader = bool Function(Element field,
    {required bool obscuredNow});

/// Whether an element is on screen, by the rule every selector uses (`ProbeFinder.isShown`).
typedef ProbeShownReader = bool Function(Element e);

/// The answer of `probe.read_field` for the field whose input is [input]. It never includes the value of a secret field: one that holds an EditableText
/// that is obscured now or was at an earlier read ([secretOf]), or that held one at an earlier read ([fieldSecretOf]), whatever the kind of the field.
/// Such a field answers `obscured: true`, no value, and `value` outside `supports`.
///
/// It reads the enabled state itself ([_enabledOf]) and never refuses a field for it: a kind whose enabled state it cannot read says so in `unsupported`.
Map<String, dynamic> readField(
  Element input, {
  required ProbeBoolReader checkedOf,
  required ProbeSecretReader secretOf,
  required ProbeFieldSecretReader fieldSecretOf,
  required ProbeShownReader shownOf,
}) {
  final widget = input.widget;
  final kind = _kindOf(widget);
  final unsupported = <String, String>{};
  void no(String property, String reason) => unsupported[property] = reason;

  final formElement = _formFieldOf(input);
  var formState = formElement == null ? null : _stateOf(formElement);
  final inGroup = formElement != null && _inputsBelow(formElement) > 1;
  // What the group around this input says, before it is set aside: an input that cannot read an error of its own must not answer "none" while the
  // group draws one (see the error check below).
  final groupHasError = inGroup && _stateOf(formElement)?.hasError == true;
  // A FormField that holds several inputs is the error of the group, not of this input: the input answers with its own error only (the error of
  // its decoration, the isError flag of a checkbox), and an input that has no error of its own has none to read.
  if (inGroup) formState = null;

  // The error of the form state is what the form says, not what is drawn, and it comes first: the decoration's error is read only when the form state
  // has none, so an error widget that cannot be read does not make an error that the form state gives unsupported.
  String? error = formState?.errorText;
  String? hint;
  String? label;
  String? helper;
  String? counter;
  int? maxLength;
  String? value;
  var obscured = false;

  String? widgetText(String property, Widget? w) {
    if (w == null) return null;
    final t = _textOfWidget(w);
    if (t == null)
      no(property,
          'the $property is a ${_unwrap(w).runtimeType} widget, not a Text, so its text cannot be read');
    return t;
  }

  final isTextField = widget is TextField || widget is DropdownButtonFormField;
  if (isTextField) {
    InputDecoration? decoration;
    if (widget is TextField && widget.decoration == null) {
      decoration =
          null; // a TextField with no decoration draws none: nothing to read, which is not a failure
    } else {
      final decorator = probeFindDecorator(input);
      if (decorator == null) {
        // The framework no longer builds an InputDecorator here: a silent null would pass every "has no error".
        throw ProbeError(
          ProbeError.internalError,
          'field_checks: no InputDecorator was found under the ${widget.runtimeType}, so its decoration cannot be read. '
          'The Flutter framework may have changed; this is a probe_agent problem, not a result about the field',
        );
      }
      decoration = decorator.decoration;
    }
    if (decoration != null) {
      error ??= decoration.errorText;
      if (error == null && decoration.error != null)
        error = widgetText('error', decoration.error);
      hint = decoration.hintText ??
          widgetText(
              'hint', _member<Widget>(() => (decoration as dynamic).hint));
      label = decoration.labelText ??
          widgetText(
              'label', _member<Widget>(() => (decoration as dynamic).label));
      helper = decoration.helperText ??
          widgetText(
              'helper', _member<Widget>(() => (decoration as dynamic).helper));
      final c =
          decoration.counterText ?? widgetText('counter', decoration.counter);
      counter = (c == null || c.isEmpty) ? null : c;
    }
    if (widget is TextField) {
      maxLength = _maxLength(widget.maxLength, widget.inputFormatters);
    } else {
      no('maxLength', 'a ${widget.runtimeType} has no max length');
    }
  } else if (widget is CupertinoTextField) {
    hint = widget.placeholder;
    maxLength = _maxLength(widget.maxLength, widget.inputFormatters);
    for (final p in const ['label', 'helper', 'counter']) {
      no(p, 'a CupertinoTextField has no $p');
    }
  } else {
    for (final p in const ['hint', 'label', 'helper', 'counter', 'maxLength']) {
      no(p, 'a ${widget.runtimeType} has no $p');
    }
  }

  // Can an error be read at all? From the input itself: a text field with a decoration, a dropdown, a Checkbox with its isError flag. From the
  // form state: any field inside a FormField of its own.
  final isCheckbox = widget is Checkbox || widget is CheckboxListTile;
  final ownError = isCheckbox ||
      (isTextField && (widget is! TextField || widget.decoration != null));
  if (!ownError && formState == null && !unsupported.containsKey('error')) {
    no(
        'error',
        inGroup
            ? 'the FormField around it holds several inputs, so its error belongs to the group, and a ${widget.runtimeType} has no error of '
                'its own; name the group by its #id'
            : 'a ${widget.runtimeType} with no decoration and no enclosing FormField has no error to read');
  }
  final flagged =
      isCheckbox && _member<bool>(() => (widget as dynamic).isError) == true;
  // A checkbox in a group whose FormField has an error: the group draws that error (its text, or a red border around the checkboxes), and a checkbox
  // that is not flagged cannot tell whose it is. "No error" would be a wrong answer, so the error of this input is unsupported then. A flagged
  // checkbox (`isError`) really has an error, and says so.
  if (isCheckbox &&
      groupHasError &&
      !flagged &&
      !unsupported.containsKey('error')) {
    no(
        'error',
        'the FormField around it holds several inputs and has an error, which belongs to the group and is not this checkbox\'s (its isError flag is off), '
            'so "no error" would not be what the screen shows; name the group by its #id');
  }
  final hasError = error != null || flagged;
  if (widget is TextField && widget.decoration == null) {
    // With or without a FormField around it (a TextFormField with `decoration: null`): only the error can still come from the form state.
    for (final p in const ['hint', 'label', 'helper', 'counter']) {
      no(p, 'this TextField has no decoration, so it shows no $p');
    }
  }

  // value and the state of the control
  // Secret is asked of every EditableText of the field, of whatever kind (a generic FormField can wrap an obscured one), and by the rule every other
  // reader uses: obscured now or at an earlier read. Each one is asked (no short circuit), so each is remembered.
  final editables = _editablesBelow(input);
  for (final e in editables) {
    if (secretOf(e)) obscured = true;
  }
  final isTextInput = widget is TextField || widget is CupertinoTextField;
  final isGeneric = kind == 'form_field';
  if (isTextInput || isGeneric || widget is DropdownButtonFormField) {
    // And of the field itself, which remembers: a FormField whose builder swaps its obscured input for a masked Text, or for a visible input on a
    // new controller, has no secret EditableText below it any more, and is still the field that held the secret. (A FormField around several
    // inputs is not the field of any one of them, so it is neither asked nor told.)
    final seen = obscured;
    if (fieldSecretOf(input, obscuredNow: seen)) obscured = true;
    if (formElement != null &&
        !identical(formElement, input) &&
        !inGroup &&
        fieldSecretOf(formElement, obscuredNow: seen)) obscured = true;
  }
  if (obscured) {
    no('value',
        'the field is obscured, or was at an earlier read, so its value is never returned');
  } else if (isTextInput &&
      editables.isNotEmpty &&
      _paintedInvisible(editables.first)) {
    // A text field the app fades to nothing or paints in transparent text (the hidden input of a PIN field, whose digits are drawn as dots by other
    // widgets): its text is not what is on screen, so it is not returned.
    no('value',
        'the EditableText of this ${widget.runtimeType} is faded to nothing or has transparent text, so its text is not what is on screen');
  } else if (isTextInput && editables.isNotEmpty) {
    value = (editables.first.widget as EditableText).controller.text;
  } else if (widget is DropdownButtonFormField) {
    value = formState?.value?.toString();
    if (formState == null)
      no('value', 'there is no FormFieldState to read the value of');
  } else if (isGeneric) {
    // A FormField that draws itself (a PIN pad that shows dots, a picker) holds a value in its state that may not be what is on screen, and may
    // be a secret no EditableText marks. So the value is returned only when the screen backs it: a visible EditableText below the field, not
    // obscured, that shows the very text of the form state.
    final stateText = formState?.value?.toString() ?? '';
    String? shown;
    var hiddenInput = false;
    for (final e in editables) {
      final w = e.widget as EditableText;
      if (shown != null || w.controller.text != stateText || !shownOf(e)) {
        continue;
      }
      if (_paintedInvisible(e)) {
        hiddenInput = true;
      } else {
        shown = w.controller.text;
      }
    }
    if (formState == null) {
      no('value', 'there is no FormFieldState to read the value of');
    } else if (shown != null) {
      value = shown;
    } else {
      no(
          'value',
          editables.isEmpty
              ? 'this ${widget.runtimeType} draws its value itself: no EditableText below it shows the value of its form state, so what is '
                  'on screen cannot be read from it; read the text it shows instead'
              : hiddenInput
              ? 'the EditableText below this ${widget.runtimeType} that holds the text of its form state is faded to nothing or has transparent text, so '
                  'its text is not what is on screen'
              : 'no visible EditableText below this ${widget.runtimeType} shows the value of its form state, so the value is not what is on screen');
    }
  } else {
    no('value',
        'a ${widget.runtimeType} has no text value; read checked instead');
  }

  bool? checked;
  if (kind == 'checkbox' || kind == 'switch' || kind == 'radio') {
    checked = checkedOf(input);
    if (checked == null)
      no('checked',
          'the checked state of this ${widget.runtimeType} cannot be read');
  } else {
    no('checked', 'a ${widget.runtimeType} is not a checkable control');
  }

  final enabled = _enabledOf(input);
  if (enabled == null) {
    no(
        'enabled',
        isGeneric
            ? 'a ${widget.runtimeType} that draws itself has no one control whose enabled state is the field\'s; check the control inside it'
            : 'the enabled state of this ${widget.runtimeType} cannot be read');
  }

  final key = widget.key is ValueKey<String>
      ? (widget.key as ValueKey<String>).value
      : (formElement?.widget.key is ValueKey<String>
          ? (formElement!.widget.key as ValueKey<String>).value
          : null);

  return probeEnforceSupports({
    'kind': kind,
    'widget': widget.runtimeType.toString(),
    'key': key,
    'supports': const <String>[],
    'unsupported': unsupported,
    'error': error,
    'hasError': hasError,
    'hint': hint,
    'label': label,
    'helper': helper,
    'counter': counter,
    'maxLength': maxLength,
    'enabled': enabled,
    'checked': checked,
    'value': value,
    'obscured': obscured,
  });
}

/// An EditableText that is built, laid out and in no hidden subtree, but that the screen does not show: under an Opacity (or an AnimatedOpacity, which builds a
/// FadeTransition) at zero, or with text painted fully transparent (the usual hidden input of a PIN field: the digits are drawn as dots by other
/// widgets). `shownOf` is the rule every selector uses and is not changed; this is the further question the value of a field must pass.
///
/// What it does not look for, so that "visible" is not taken for more than it is: an EditableText covered by another widget, clipped away, painted in
/// the colour of its background, or in a very small font.
bool _paintedInvisible(Element editable) {
  final w = editable.widget as EditableText;
  final c = w.style.color;
  // ignore: deprecated_member_use
  if (c != null && ((c.value >> 24) & 0xFF) == 0) return true;
  final fg = w.style.foreground;
  if (fg != null) {
    // ignore: deprecated_member_use
    if (((fg.color.value >> 24) & 0xFF) == 0) return true;
  }
  var hidden = false;
  editable.visitAncestorElements((a) {
    final x = a.widget;
    double? opacity;
    if (x is Opacity) {
      opacity = x.opacity;
    } else if (x is FadeTransition) {
      // An AnimatedOpacity builds a FadeTransition, so it is seen here, at the opacity it has now.
      opacity = x.opacity.value;
    }
    if (opacity != null && opacity <= 0) {
      hidden = true;
      return false;
    }
    return true;
  });
  return hidden;
}

/// The one place that makes an answer keep its word: a property that `unsupported` names is not in `supports` and reads as nothing (null, and
/// `hasError: false` for the error), whatever the readers above found on their way. `supports` is every other property.
@visibleForTesting
Map<String, dynamic> probeEnforceSupports(Map<String, dynamic> answer) {
  final unsupported = answer['unsupported'] as Map<String, String>;
  for (final p in probeFieldProperties) {
    if (unsupported.containsKey(p)) answer[p] = null;
  }
  if (unsupported.containsKey('error')) answer['hasError'] = false;
  answer['supports'] = [
    for (final p in probeFieldProperties)
      if (!unsupported.containsKey(p)) p
  ];
  return answer;
}

/// Whether the field [input] takes input, read from what each widget says about itself, by the rule its own build uses; null when this kind of
/// widget has no enabled state that can be read (a FormField that draws itself). Callbacks of generic widgets are read through `dynamic`: a
/// `ValueChanged<T?>` read through `Radio<dynamic>` fails a type check.
bool? _enabledOf(Element input) {
  final w = input.widget;
  if (w is TextField) return w.enabled ?? w.decoration?.enabled ?? true;
  if (w is CupertinoTextField) return w.enabled;
  if (w is Checkbox) return w.onChanged != null;
  if (w is CupertinoCheckbox) return w.onChanged != null;
  if (w is Switch) return w.onChanged != null;
  if (w is SwitchListTile) return w.onChanged != null;
  if (w is CupertinoSwitch) return w.onChanged != null;
  if (w is CheckboxListTile) {
    // The tile gives its checkbox `enabled ?? true ? onChanged : null`.
    return (_member<bool>(() => (w as dynamic).enabled as bool?) ?? true) &&
        w.onChanged != null;
  }
  if (w is Radio || w is CupertinoRadio) return _radioEnabled(input);
  if (w is RadioListTile) {
    final own = _radioEnabled(input, viaRawOnly: true);
    if (own != null) return own;
    // No RawRadio below it: the Radio the tile builds says it (the tile hands it its own enabled state, or its onChanged).
    final radio = _firstBelow(input, (x) => x is Radio || x is CupertinoRadio);
    return radio == null ? null : _radioEnabled(radio);
  }
  if (w is DropdownButtonFormField) {
    // The button the field builds: DropdownButton is enabled when it has items and an onChanged.
    final button = _firstBelow(input, (x) => x is DropdownButton);
    return button == null ? null : _dropdownEnabled(button.widget);
  }
  if (w is DropdownButton) return _dropdownEnabled(w);
  return null;
}

/// Whether a DropdownButton opens: it needs at least one item and an onChanged (the framework's own rule). null when that cannot be told.
bool? _dropdownEnabled(Widget button) {
  try {
    final dynamic b = button;
    final items = b.items as List<Object?>?;
    return items != null && items.isNotEmpty && b.onChanged != null;
  } catch (_) {
    return null;
  }
}

/// [_enabledOf] for a reader outside this file (`is enabled` and `is disabled` read a radio, a list tile with a control and a dropdown with it).
bool? probeEnabledOf(Element input) => _enabledOf(input);

Element? _firstBelow(Element e, bool Function(Widget) test) {
  Element? found;
  void visit(Element c) {
    if (found != null) return;
    if (test(c.widget)) {
      found = c;
      return;
    }
    c.visitChildren(visit);
  }

  e.visitChildren(visit);
  return found;
}

/// Whether a radio (a Radio, a CupertinoRadio, or with [viaRawOnly] a RadioListTile) takes input; null when that cannot be told.
///
/// Since the RadioGroup API a radio is enabled by `enabled ?? (onChanged != null || a registry, its own or a RadioGroup above it)`, and it hands
/// that answer to the RawRadio it builds: that is the one read, where there is a RawRadio (found by its class name, as it does not exist on the
/// oldest Flutter this package supports). Where there is none:
///  - a Flutter before that API (the radio has no `groupRegistry`): enabled when it has an onChanged;
///  - else its own `enabled`, else true when it has an onChanged or a registry of its own;
///  - else null: a radio with neither is disabled, or is in a RadioGroup that was not recognised (a build that renames classes), and the agent
///    does not guess which.
bool? _radioEnabled(Element radio, {bool viaRawOnly = false}) {
  final raw = _firstBelow(radio, (x) {
    final name = x.runtimeType.toString();
    return name == 'RawRadio' || name.startsWith('RawRadio<');
  });
  if (raw != null) {
    try {
      final Object? e = (raw.widget as dynamic).enabled;
      if (e is bool) return e;
    } catch (_) {
      // not the framework's RawRadio: fall through to the radio's own members
    }
  }
  if (viaRawOnly) return null;
  try {
    final dynamic w = radio.widget;
    final hasOnChanged = w.onChanged != null;
    Object? registry;
    try {
      registry = w.groupRegistry;
    } on NoSuchMethodError {
      return hasOnChanged; // before the RadioGroup API
    }
    final Object? own = w.enabled;
    if (own is bool) return own;
    if (hasOnChanged || registry != null) return true;
    return null;
  } catch (_) {
    return null;
  }
}

/// The longest text a field takes: its maxLength, else the limit of a LengthLimitingTextInputFormatter, else null.
int? _maxLength(int? maxLength, List<TextInputFormatter>? formatters) {
  if (maxLength != null && maxLength > 0)
    return maxLength; // TextField.noMaxLength is -1
  if (formatters != null) {
    for (final f in formatters) {
      if (f is LengthLimitingTextInputFormatter &&
          f.maxLength != null &&
          f.maxLength! > 0) return f.maxLength;
    }
  }
  return null;
}
