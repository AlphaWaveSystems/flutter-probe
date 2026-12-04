package mcp

import (
	"slices"
	"testing"
)

func TestBuildTestArgsPassesIncludeTags(t *testing.T) {
	args, err := buildTestArgs(map[string]string{"paths": "tests/", "include_tags": "dev,pull-request", "exclude_tags": "wip"})
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"test", "tests/", "--include-tags", "dev,pull-request", "--exclude-tags", "wip"}
	if !slices.Equal(args, want) {
		t.Fatalf("got %v, want %v", args, want)
	}
	if _, err := buildTestArgs(map[string]string{"include_tags": "-y"}); err == nil {
		t.Error("a consent flag smuggled through include_tags must be refused")
	}
	if _, ok := testRunProps["include_tags"]; !ok {
		t.Error("the include_tags parameter must be in the tool schema")
	}
	if a, err := buildTestArgs(map[string]string{"tag": "smoke"}); err != nil || !slices.Equal(a, []string{"test", "--tag", "smoke"}) {
		t.Errorf("tag stays an alias: %v %v", a, err)
	}
}
