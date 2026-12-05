//go:build !windows

package mcp

import (
	"strings"
	"testing"
)

// run_tests and start_tests tell an agent about the html formats and --test-suite-name, and the flags reach probe test as given.
func TestRunTestsDescribesReportFormats(t *testing.T) {
	for _, tool := range tools {
		if tool.Name != "run_tests" {
			continue
		}
		for _, want := range []string{"html-detailed", "self-contained", "--test-suite-name NAME", `"steps"`} {
			if !strings.Contains(tool.Description, want) {
				t.Errorf("run_tests description lacks %q", want)
			}
		}
		return
	}
	t.Fatal("no run_tests tool")
}

func TestRunTestsPassesReportFormatFlagsThrough(t *testing.T) {
	useFakeProbe(t)
	s := &Server{}
	for _, flags := range []string{
		"--format html -o reports/r.html",
		"--format html-detailed -o reports/r.html",
		"--format junit --test-suite-name Nightly",
	} {
		text, isErr, rpcErr := call(t, s, "run_tests", map[string]string{"paths": "a.probe", "flags": flags})
		if rpcErr != nil || isErr {
			t.Fatalf("%q: isErr = %v, rpcErr = %v, text = %s", flags, isErr, rpcErr, text)
		}
		if !strings.Contains(text, flags) {
			t.Errorf("flags %q did not reach probe test: %s", flags, text)
		}
	}
}

// format "json" asks for the JSON document; an html --format next to it is a conflict the caller must resolve, not something to override.
func TestRunTestsJSONFormatRefusesHTMLFlag(t *testing.T) {
	useFakeProbe(t)
	text, isErr, _ := call(t, &Server{}, "run_tests", map[string]string{"paths": "a.probe", "format": "json", "flags": "--format html-detailed"})
	if !isErr || !strings.Contains(text, "conflicts") {
		t.Errorf("isErr = %v, text = %s", isErr, text)
	}
}

func TestGenerateReportFormat(t *testing.T) {
	useFakeProbe(t)
	s := &Server{}
	text, isErr, _ := call(t, s, "generate_report", map[string]string{"input": "reports/r.json", "format": "html-detailed"})
	if isErr || !strings.Contains(text, "--format html-detailed") {
		t.Errorf("html-detailed did not reach probe report: isErr=%v %s", isErr, text)
	}
	text, isErr, _ = call(t, s, "generate_report", map[string]string{"input": "reports/r.json"})
	if isErr || strings.Contains(text, "--format") {
		t.Errorf("no format must leave the command as it was: isErr=%v %s", isErr, text)
	}
	text, isErr, _ = call(t, s, "generate_report", map[string]string{"input": "reports/r.json", "format": "pdf"})
	if !isErr || !strings.Contains(text, "html-detailed") {
		t.Errorf("a bad format must be refused with the choices: isErr=%v %s", isErr, text)
	}
	for _, tool := range tools {
		if tool.Name == "generate_report" {
			if p, ok := tool.InputSchema.Properties["format"]; !ok || !strings.Contains(p.Description, "html-detailed") {
				t.Errorf("generate_report schema lacks format: %+v", tool.InputSchema.Properties)
			}
		}
	}
}
