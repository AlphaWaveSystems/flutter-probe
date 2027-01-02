import 'package:flutter/semantics.dart' show SemanticsProperties;
import 'package:flutter/widgets.dart';

/// Issue #852: the state a control says of itself in the [Semantics] it builds, read from the widgets (the semantics tree need not be on).
/// [Semantics] is a widgets-layer class, so this is the same for a control of `package:flutter/material.dart` and for one of
/// `package:material_ui` or `cupertino_ui`, whose classes the agent does not know.

/// What [read] gives for the first [Semantics] on each branch of [root] (itself included) that says it. What a control holds does not speak
/// for it, so a branch ends there. null when a branch ends at a [Semantics] that [stop] names first: a control that does not say its state,
/// and what is below it is its content.
List<bool>? semanticStates(Element root, bool? Function(SemanticsProperties p) read, {bool Function(SemanticsProperties p)? stop}) {
  final said = <bool>[];
  var stopped = false;
  void visit(Element e) {
    if (stopped) return;
    final w = e.widget;
    if (w is Semantics) {
      final v = read(w.properties);
      if (v != null) {
        said.add(v);
        return;
      }
      if (stop != null && stop(w.properties)) {
        stopped = true;
        return;
      }
    }
    e.visitChildren(visit);
  }

  visit(root);
  return stopped ? null : said;
}

/// What [read] gives for the nearest [Semantics] above [e] that says it, or null.
bool? semanticStateAbove(Element e, bool? Function(SemanticsProperties p) read) {
  bool? found;
  e.visitAncestorElements((a) {
    final w = a.widget;
    if (w is Semantics) found = read(w.properties);
    return found == null;
  });
  return found;
}

bool? semanticEnabled(SemanticsProperties p) => p.enabled;

/// [semanticEnabled] of a [Semantics] that also says it is a control. A `ListTile` with no `onTap` says "enabled" and is nothing to act on, so a
/// selector's state word does not take it (FP-279).
bool? semanticControlEnabled(SemanticsProperties p) =>
    p.button == true || p.link == true || p.textField == true || p.onTap != null || semanticChecked(p) != null ? p.enabled : null;

/// A checkbox and a radio say `checked`, a switch says `toggled`. A mixed checkbox says `checked: false`, which is how its class is read too.
bool? semanticChecked(SemanticsProperties p) => p.checked ?? p.toggled;

/// Whether the control [root], named [name] and of a class the agent does not know, is enabled; null when its Semantics do not say.
///
/// Measured on the framework's controls, which the packages were split from (test/design_library_neutral_test.dart):
///  - a `CupertinoButton` and a `DropdownButton` say that they are a button and not whether they are enabled;
///  - the sliders say nothing in a widget (the render object does);
///  - a `PopupMenuButton` says nothing of its own, and the button it may hold is the app's: what is found below it is not its state;
///  - an `InputChip` says whether a tap on it does something: one that can only be deleted says "disabled" while its delete button works.
bool? controlSaysEnabled(Element root, String name) {
  if (name == 'PopupMenuButton') return null;
  final said = semanticStates(root, semanticEnabled, stop: (p) => p.button != null);
  final enabled = _oneAnswer(said);
  if (enabled == false && name == 'InputChip') {
    var tappable = false;
    void visit(Element e) {
      final w = e.widget;
      if (w is GestureDetector && w.onTap != null) tappable = true;
      if (!tappable) e.visitChildren(visit);
    }

    visit(root);
    if (tappable) return null; // its delete button
  }
  return enabled;
}

/// Whether the control [root], named [name] and of a class the agent does not know, is checked; null when its Semantics do not say. A chip's
/// state is its `selected` (`checked` on the web); a list tile's `selected` is another thing than the value of its control, and is not read.
bool? controlSaysChecked(Element root, String name) {
  if (name == 'FilterChip' || name == 'ChoiceChip') {
    return _oneAnswer(semanticStates(root, (p) => p.selected ?? p.checked));
  }
  return _oneAnswer(semanticStates(root, semanticChecked));
}

bool? _oneAnswer(List<bool>? said) => said != null && said.toSet().length == 1 ? said.first : null;
