/// The build_runner [Builder] that scans annotated Dart libraries for
/// `@ProbeSuite` / `@ProbeTest` / `@ProbeRecipe` / `@ProbeCompositeTest`
/// and emits matching `.probe`
/// files into `tests/generated/`.
library;

import 'package:analyzer/dart/constant/value.dart';
import 'package:analyzer/dart/element/element.dart';
import 'package:build/build.dart';
import 'package:source_gen/source_gen.dart';

import 'probe_emitter.dart';
import 'source_lines.dart';

class ProbeBuilder implements Builder {
  /// Maps `lib/<anything>.dart` → `tests/generated/<anything>.probe`.
  /// The `{{}}` capture is a build_runner pattern: it preserves whatever
  /// path component matched.
  @override
  final Map<String, List<String>> buildExtensions = const {
    'lib/{{}}.dart': ['tests/generated/{{}}.probe'],
  };

  @override
  Future<void> build(BuildStep buildStep) async {
    // Cheap source-text pre-check: skip files that don't even mention our
    // annotations. Avoids invoking the analyzer for every Dart file in the
    // user's project.
    final source = await buildStep.readAsString(buildStep.inputId);
    if (!source.contains('@ProbeSuite') &&
        !source.contains('@ProbeTest') &&
        !source.contains('@ProbeRecipe') &&
        !source.contains('@ProbeCompositeTest')) {
      return;
    }

    if (!await buildStep.resolver.isLibrary(buildStep.inputId)) {
      return;
    }
    final library = await buildStep.inputLibrary;
    final reader = LibraryReader(library);

    final emitter = ProbeEmitter();
    emitter.emitHeader(buildStep.inputId.path);

    // The generated file lists the annotated elements in the order they are
    // written in the source: the analyzer hands them over grouped by kind
    // (classes, then functions, then variables), so they are sorted by their
    // position first.
    final elements = reader.allElements.toList();
    final index = <Element, int>{
      for (var i = 0; i < elements.length; i++) elements[i]: i,
    };
    final ordered = [...elements]..sort((a, b) {
        final byPosition = _offsetOf(a).compareTo(_offsetOf(b));
        return byPosition != 0 ? byPosition : index[a]!.compareTo(index[b]!);
      });

    // Where each generator annotation starts in the Dart file, for the source
    // map. The analyzer and the parser list them in the same order; if the
    // counts differ (a part file, an annotation the parser reads differently)
    // no line is written, and the header still names the file.
    final located = _locate(source, ordered);
    var nextAnnotation = 0;

    for (final element in ordered) {
      // analyzer 8+ wraps annotations in a Metadata object; pre-8 returned
      // a List<ElementAnnotation> directly. We're pinned to >=8.
      // ignore: deprecated_member_use
      for (final annotation in element.metadata.annotations) {
        final value = annotation.computeConstantValue();
        if (value == null) {
          // A Probe annotation whose constant cannot be evaluated (a
          // misspelled step such as `Tapp(...)`, a missing import) must fail
          // the build, never be skipped.
          final src = annotation.toSource();
          if (_probeAnnotation.hasMatch(src)) {
            throw InvalidGenerationSourceError(
              'FlutterProbe: ${src.split('(').first} on '
              '"${element.displayName}" has a step or value that could not '
              'be resolved (check spelling and imports). No test was '
              'generated for it.',
              element: element,
            );
          }
          continue;
        }
        final typeName = _typeNameOf(value);
        if (!_generatorAnnotations.contains(typeName)) {
          // A step or selector used as an annotation (`@Tap(...)`) is not a
          // test: say so instead of dropping it without a word.
          if (_isProbeType(value)) {
            _warnIgnored(buildStep, element, '@$typeName',
                'it is a step, not a test; put it inside the steps of a '
                '@ProbeTest, @ProbeSuite or @ProbeRecipe');
          }
          continue;
        }
        final at = located == null ? null : located[nextAnnotation++].lines;
        try {
          _emit(emitter, typeName, value, at);
        } on ProbeGenException catch (e) {
          throw InvalidGenerationSourceError(
            'FlutterProbe: @$typeName on "${element.displayName}": $e',
            element: element,
          );
        }
      }
      _warnIgnoredMembers(buildStep, element);
    }

    if (emitter.isEmpty) {
      return;
    }

    final outputId = _outputIdFor(buildStep.inputId);
    await buildStep.writeAsString(outputId, emitter.toString());
  }

  /// `lib/screens/login.dart` → AssetId `tests/generated/screens/login.probe`.
  AssetId _outputIdFor(AssetId input) {
    final path = input.path;
    assert(path.startsWith('lib/') && path.endsWith('.dart'),
        'unexpected input path: $path');
    final relative = path.substring(4, path.length - 5);
    return AssetId(input.package, 'tests/generated/$relative.probe');
  }
}

final _probeAnnotation =
    RegExp(r'^@?Probe(Suite|Test|Recipe|CompositeTest)\b');

/// The annotations the generator turns into ProbeScript.
const _generatorAnnotations = {
  'ProbeSuite',
  'ProbeTest',
  'ProbeRecipe',
  'ProbeCompositeTest',
};

/// Where [element] starts in its source file, so annotated elements can be
/// put back in source order. An element without a position sorts first.
int _offsetOf(Element element) {
  try {
    return element.firstFragment.offset;
  } catch (_) {
    return 0;
  }
}

/// True when [value] is an instance of a class declared by
/// flutter_probe_annotation.
bool _isProbeType(DartObject value) {
  final uri = value.type?.element?.library?.uri;
  return uri != null &&
      uri.scheme == 'package' &&
      uri.pathSegments.isNotEmpty &&
      uri.pathSegments.first == 'flutter_probe_annotation';
}

/// Builds the warning for an annotation the generator does not use, so it is
/// never dropped silently.
void _warnIgnored(
    BuildStep buildStep, Element element, String annotation, String reason) {
  log.warning('FlutterProbe: $annotation on "${_describe(element)}" in '
      '${buildStep.inputId.path} is ignored: $reason.');
}

/// `Class.member` for a member, the plain name otherwise.
String _describe(Element element) {
  final parent = element.enclosingElement;
  final name = element.displayName;
  if (parent is InterfaceElement) return '${parent.displayName}.$name';
  return name;
}

/// The generator reads annotations on top-level classes, functions and
/// variables only. A Probe annotation on a member of a class (a method, field,
/// getter or constructor) never reached it: warn so the test is not missing
/// without a word.
void _warnIgnoredMembers(BuildStep buildStep, Element element) {
  if (element is! InterfaceElement) return;
  final members = <Element>[
    ...element.methods,
    ...element.fields,
    ...element.getters,
    ...element.setters,
    ...element.constructors,
  ];
  for (final member in members) {
    // ignore: deprecated_member_use
    for (final annotation in member.metadata.annotations) {
      final src = annotation.toSource();
      final match = _probeAnnotation.firstMatch(src);
      if (match != null) {
        _warnIgnored(
            buildStep,
            member,
            '@${src.replaceFirst('@', '').split('(').first}',
            'the generator reads annotations on top-level classes, functions '
                'and variables only; move it to the class or to a top-level '
                'function');
      }
    }
  }
}

void _emit(ProbeEmitter emitter, String typeName, DartObject value,
    SourceLines? at) {
  switch (typeName) {
    case 'ProbeSuite':
      emitter.emitSuite(value, at: at);
    case 'ProbeTest':
      emitter.emitTest(value, line: at?.line);
    case 'ProbeRecipe':
      emitter.emitRecipe(value, line: at?.line);
    case 'ProbeCompositeTest':
      emitter.emitCompositeTest(value, line: at?.line);
  }
}

/// The parsed position of every generator annotation in [elements], in the
/// order [ProbeBuilder.build] visits them, or null when the parser and the
/// analyzer disagree about which annotations there are.
List<LocatedAnnotation>? _locate(String source, List<Element> elements) {
  final expected = <String>[];
  for (final element in elements) {
    // ignore: deprecated_member_use
    for (final annotation in element.metadata.annotations) {
      final value = annotation.computeConstantValue();
      if (value == null) continue;
      final typeName = _typeNameOf(value);
      if (_generatorAnnotations.contains(typeName)) expected.add(typeName);
    }
  }
  final found = locateAnnotations(source, _generatorAnnotations);
  if (found.length != expected.length) return null;
  for (var i = 0; i < found.length; i++) {
    if (found[i].typeName != expected[i]) return null;
  }
  return found;
}

/// Builder factory entry point referenced by `build.yaml`.
Builder probeBuilder(BuilderOptions _) => ProbeBuilder();

/// Returns the simple class name of a constant value's type, working across
/// the analyzer 7→8+ element-model migration. Returns the empty string if
/// the type name can't be determined.
String _typeNameOf(DartObject value) {
  final type = value.type;
  if (type == null) return '';
  // toString() yields e.g. "ProbeSuite" or "ProbeSuite*" depending on
  // analyzer version. Strip suffix decorations and any generic args.
  final repr = type.getDisplayString();
  final lt = repr.indexOf('<');
  final base = lt < 0 ? repr : repr.substring(0, lt);
  return base.replaceAll('*', '').replaceAll('?', '');
}
