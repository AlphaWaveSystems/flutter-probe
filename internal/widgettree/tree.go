// Package widgettree turns the agent's text dump of the widget tree into a nested structure, so `probe hierarchy
// --format json` and the MCP tool get_widget_tree can hand a program a tree it can walk instead of text to parse.
package widgettree

import (
	"encoding/json"
	"strings"
)

// Node is one widget of the dump.
type Node struct {
	Type     string  `json:"type"`
	Key      string  `json:"key,omitempty"` // the key as the agent prints it; empty when the widget has none
	Children []*Node `json:"children,omitempty"`
}

// Parse reads the dump (one "Type(key=...)" line per widget, two spaces per level; the compact "Type key=..." form is read too) into its root widgets. A line
// that is not in that shape is kept as a widget whose type is the line, so nothing the agent printed is lost. A
// default "key=null" is no key. A line indented deeper than its predecessor by more than one level becomes a child
// of that predecessor.
func Parse(tree string) []*Node {
	var roots []*Node
	type frame struct {
		depth int
		node  *Node
	}
	var stack []frame
	for _, line := range strings.Split(strings.ReplaceAll(tree, "\r\n", "\n"), "\n") {
		trimmed := strings.TrimLeft(line, " ")
		if strings.TrimSpace(trimmed) == "" {
			continue
		}
		depth := (len(line) - len(trimmed)) / 2
		n := &Node{Type: strings.TrimRight(trimmed, " \t")}
		if typ, key, ok := splitLine(n.Type); ok {
			n.Type = typ
			if key != "null" {
				n.Key = key
			}
		}
		for len(stack) > 0 && stack[len(stack)-1].depth >= depth {
			stack = stack[:len(stack)-1]
		}
		if len(stack) == 0 {
			roots = append(roots, n)
		} else {
			p := stack[len(stack)-1].node
			p.Children = append(p.Children, n)
		}
		stack = append(stack, frame{depth, n})
	}
	return roots
}

// splitLine splits "Type(key=value)", the agent's dump, or "Type key=value", the compact form of the MCP tool (a
// widget without a key prints just "Type"), into its type and key value.
func splitLine(s string) (typ, key string, ok bool) {
	if strings.HasSuffix(s, ")") {
		if i := strings.Index(s, "(key="); i > 0 {
			return s[:i], s[i+len("(key=") : len(s)-1], true
		}
	}
	if i := strings.Index(s, " key="); i > 0 && !strings.ContainsAny(s[:i], " (") {
		return s[:i], s[i+len(" key="):], true
	}
	return "", "", false
}

// JSON renders the dump as indented JSON: {"widgets": [ {type, key?, children?}, ... ]}. An empty dump gives an
// empty list, never null.
func JSON(tree string) (string, error) {
	roots := Parse(tree)
	if roots == nil {
		roots = []*Node{}
	}
	var b strings.Builder
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false) // keys print as [<'email'>], not [\u003c'email'\u003e]
	enc.SetIndent("", "  ")
	if err := enc.Encode(struct {
		Widgets []*Node `json:"widgets"`
	}{roots}); err != nil {
		return "", err
	}
	return strings.TrimRight(b.String(), "\n"), nil
}

// Extract returns the tree an `dump widget tree` step printed between its [widget_tree] markers, or "" when the
// output has none. Output that lacks the closing marker yields what follows the opening one.
func Extract(out string) string {
	const open, closing = "[widget_tree]", "[/widget_tree]"
	start := strings.Index(out, open)
	if start == -1 {
		return ""
	}
	start += len(open)
	if end := strings.Index(out[start:], closing); end != -1 {
		return strings.TrimSpace(out[start : start+end])
	}
	return strings.TrimSpace(out[start:])
}
