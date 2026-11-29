package ide

import "encoding/json"

// method is one method the transport answers. touches says what a call can reach. A method that changes anything, or that
// asks a person a question, does not belong in this table: TestMethodsAreReadOnly keeps the names to read-only verbs.
type method struct {
	name    string
	summary string
	touches []string
	run     func(params json.RawMessage) (any, *rpcError)
}

// methods is the whole surface. A new method is added here and to the list in TestMethodsAreTheDocumentedSet, so the surface
// cannot grow without that list changing in review.
var methods = []method{
	{
		name:    "lint_text",
		summary: "Lints the text of an editor buffer as probe lint lints a file: the program rules and the reference rules, with the workspace's probe.yaml.",
		touches: []string{"files inside the workspace root"},
		run:     lintText,
	},
	{
		name:    "list_devices",
		summary: "Lists the connected emulators and simulators, as probe device list does.",
		touches: []string{"devices: reads their state from adb and simctl"},
		run:     listDevices,
	},
}

// lookup finds a method by its name.
func lookup(name string) (method, bool) {
	for _, m := range methods {
		if m.name == name {
			return m, true
		}
	}
	return method{}, false
}
