package runner

import "strings"

// bindText reads the text of a recipe argument in the caller's scope: <variable> placeholders, <random.*> generators, ${NAME} references and l10n keys are
// expanded at the call, so the recipe sees the values of the call and not the names of the caller's variables (a recipe that passes <user> on to another
// recipe with a parameter of the same name would otherwise bind <user> to itself). A generator is read once per call, so the parameter has one value
// wherever the recipe uses it (before, a generator in an argument reached the recipe as the text "<random.uuid>"). The flag says whether the text holds a
// tainted value, so the parameter it is bound to is tainted too.
func (e *Executor) bindText(raw string) (string, bool) {
	if !strings.Contains(raw, "<") && !strings.Contains(raw, "${") && !strings.Contains(raw, "\x1el10n:") {
		return raw, false
	}
	out, by := e.resolveT(raw)
	return out, len(by) > 0
}
