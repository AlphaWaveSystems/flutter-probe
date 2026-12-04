/// Finds where each generator annotation, and the tests and recipes written
/// inside a `@ProbeSuite`, start in a Dart source file, so the emitter can
/// write a source map into the generated `.probe` file.
///
/// The source is parsed on its own (no resolution): only positions are
/// needed, and the constant values still come from the analyzer.
library;

import 'package:analyzer/dart/analysis/utilities.dart';
import 'package:analyzer/dart/ast/ast.dart';

import 'probe_emitter.dart' show SourceLines;

/// One generator annotation found in the source text.
class LocatedAnnotation {
  LocatedAnnotation(this.typeName, this.lines);

  /// `ProbeTest`, `ProbeSuite`, ... without any import prefix.
  final String typeName;
  final SourceLines lines;
}

/// The generator annotations of [source] in the order the analyzer reports
/// them: declaration by declaration in source order, a top-level variable list
/// (`@ProbeTest(...) var a, b;`) once per variable.
///
/// [generatorTypes] are the annotation class names that produce ProbeScript.
/// A source that does not parse gives an empty list (the analyzer reports
/// that error itself).
List<LocatedAnnotation> locateAnnotations(
    String source, Set<String> generatorTypes) {
  final CompilationUnit unit;
  try {
    unit = parseString(content: source, throwIfDiagnostics: false).unit;
  } catch (_) {
    return const [];
  }
  final out = <LocatedAnnotation>[];
  for (final declaration in unit.declarations) {
    final copies = declaration is TopLevelVariableDeclaration
        ? declaration.variables.variables.length
        : 1;
    for (final annotation in declaration.metadata) {
      final typeName = _generatorName(annotation, generatorTypes);
      if (typeName.isEmpty) continue;
      final lines = SourceLines(
        _lineOf(unit, annotation.offset),
        recipes: _listedLines(unit, annotation, 'recipes'),
        tests: _listedLines(unit, annotation, 'tests'),
      );
      for (var i = 0; i < copies; i++) {
        out.add(LocatedAnnotation(typeName, lines));
      }
    }
  }
  return out;
}

/// The generator class an annotation names: `ProbeTest` for `@ProbeTest(...)`,
/// `@p.ProbeTest(...)` and `@ProbeTest.new(...)`; empty for any other.
String _generatorName(Annotation annotation, Set<String> generatorTypes) {
  for (final part in annotation.name.toSource().split('.')) {
    if (generatorTypes.contains(part)) return part;
  }
  return '';
}

int _lineOf(CompilationUnit unit, int offset) =>
    unit.lineInfo.getLocation(offset).lineNumber;

/// The line of each element of the list literal passed as the named argument
/// [argName], when every element is a plain constructor call. Empty when the
/// argument is absent or is anything else (a constant, a spread): the emitter
/// then points those tests at the annotation itself.
List<int> _listedLines(
    CompilationUnit unit, Annotation annotation, String argName) {
  // The argument node types differ between analyzer versions (NamedExpression
  // before 13, NamedArgument from it), so an argument is read through the
  // generic node interface: its source starts with `name:`, and its value is
  // its child list literal.
  final label = RegExp('^$argName\\s*:');
  final args = annotation.arguments?.arguments ?? const [];
  for (final AstNode arg in args) {
    if (!label.hasMatch(arg.toSource())) continue;
    final lists = arg.childEntities.whereType<ListLiteral>().toList();
    if (lists.length != 1) return const [];
    final lines = <int>[];
    for (final element in lists.single.elements) {
      if (element is! MethodInvocation &&
          element is! InstanceCreationExpression) {
        return const [];
      }
      lines.add(_lineOf(unit, element.offset));
    }
    return lines;
  }
  return const [];
}
