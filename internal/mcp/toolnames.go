package mcp

// ToolNames returns the name of every tool the server lists, in the order of tools/list. The compatibility matrix guard
// (scripts/mcp_tools_matrix_test.go) reads it, so a tool added to the server without a row in docs/compat/mcp-tools.txt fails the build.
func ToolNames() []string {
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		names = append(names, t.Name)
	}
	return names
}
