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

/// The nearest FormField above [input] (or the input itself when it is one), unless the climb meets a boundary first. Null when there is none.
Element? _formFieldOf(Element input) {
  if (input.widget is FormField) return input;
  Element? found;
  var depth = 0;
  input.visitAncestorElements((a) {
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

EditableText? _editableBelow(Element input) {
  EditableText? found;
  void visit(Element c) {
    if (found != null) return;
    if (c.widget is EditableText) {
      found = c.widget as EditableText;
      return;
    }
    c.visitChildren(visit);
  }

  input.visitChildren(visit);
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

/// What [readField] needs from the executor, which owns the readers of the checked and the enabled state.
typedef ProbeBoolReader = bool? Function(Element e);

/// The answer of `probe.read_field` for the field whose input is [input]. It never includes the value of an obscured field.
Map<String, dynamic> readField(
  Element input, {
  required ProbeBoolReader checkedOf,
  required ProbeBoolReader disabledOf,
}) {
  final widget = input.widget;
  final kind = _kindOf(widget);
  final unsupported = <String, String>{};
  void no(String property, String reason) => unsupported[property] = reason;

  final formElement = _formFieldOf(input);
  var formState = formElement == null ? null : _stateOf(formElement);
  if (formElement != null && _inputsBelow(formElement) > 1) {
    // A FormField that holds several inputs is the error of the group, not of this input.
    formState = null;
    no('error',
        'the FormField around it holds several inputs, so its error belongs to the group; name the group by its #id');
  }

  String? error;
  var hasError = false;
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
      error = decoration.errorText;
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

  // The error of the form state is what the form says, not what is drawn.
  if (formState != null) {
    final stateError = formState.errorText;
    if (stateError != null) error = stateError;
  }
  hasError = error != null;
  if ((widget is Checkbox || widget is CheckboxListTile) &&
      _member<bool>(() => (widget as dynamic).isError) == true) hasError = true;

  // Can an error be read at all? A text field with a decoration, a dropdown, a field inside a FormField, a Checkbox with its isError flag.
  final errorReadable = (isTextField &&
          !unsupported.containsKey('error') &&
          (widget is! TextField || widget.decoration != null)) ||
      formState != null ||
      widget is Checkbox ||
      widget is CheckboxListTile;
  if (!errorReadable && !unsupported.containsKey('error')) {
    no('error',
        'a ${widget.runtimeType} with no decoration and no enclosing FormField has no error to read');
  }
  if (isTextField &&
      widget is TextField &&
      widget.decoration == null &&
      formState == null) {
    for (final p in const ['hint', 'label', 'helper', 'counter']) {
      no(p, 'this TextField has no decoration, so it shows no $p');
    }
  }

  // value and the state of the control
  final editable = (widget is TextField || widget is CupertinoTextField)
      ? _editableBelow(input)
      : null;
  if (editable != null) {
    obscured = editable.obscureText;
    value = obscured ? null : editable.controller.text;
  } else if (widget is DropdownButtonFormField || (kind == 'form_field')) {
    value = formState?.value?.toString();
    if (formState == null)
      no('value', 'there is no FormFieldState to read the value of');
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

  bool? enabled;
  final disabled = disabledOf(input);
  if (disabled == null) {
    no('enabled',
        'the enabled state of this ${widget.runtimeType} cannot be read');
  } else {
    enabled = !disabled;
  }

  final key = widget.key is ValueKey<String>
      ? (widget.key as ValueKey<String>).value
      : (formElement?.widget.key is ValueKey<String>
          ? (formElement!.widget.key as ValueKey<String>).value
          : null);

  return {
    'kind': kind,
    'widget': widget.runtimeType.toString(),
    'key': key,
    'supports': [
      for (final p in probeFieldProperties)
        if (!unsupported.containsKey(p)) p
    ],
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
  };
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
