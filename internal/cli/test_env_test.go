package cli

import (
	"reflect"
	"strings"
	"testing"
)

func TestParseEnvFlags(t *testing.T) {
	tests := []struct {
		name    string
		in      []string
		want    map[string]string
		wantErr string
	}{
		{"none", nil, nil, ""},
		{"one", []string{"USER=ana"}, map[string]string{"USER": "ana"}, ""},
		{"several", []string{"A=1", "B=2"}, map[string]string{"A": "1", "B": "2"}, ""},
		{"later wins", []string{"A=1", "A=2"}, map[string]string{"A": "2"}, ""},
		{"empty value", []string{"A="}, map[string]string{"A": ""}, ""},
		{"value holds equals", []string{"URL=http://x/?a=b"}, map[string]string{"URL": "http://x/?a=b"}, ""},
		{"value holds spaces", []string{"MSG=hello big world"}, map[string]string{"MSG": "hello big world"}, ""},
		{"no equals", []string{"USER"}, nil, "not NAME=VALUE"},
		{"empty name", []string{"=x"}, nil, "not NAME=VALUE"},
		{"digit first", []string{"1A=x"}, nil, "not NAME=VALUE"},
		{"dash in name", []string{"A-B=x"}, nil, "not NAME=VALUE"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := parseEnvFlags(tc.in)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("err = %v, want it to contain %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("got %v, want %v", got, tc.want)
			}
		})
	}
}

// A refused pair does not put its value in the message: it can be a credential.
func TestParseEnvFlagsErrorHidesValue(t *testing.T) {
	_, err := parseEnvFlags([]string{"bad-name=topsecretvalue"})
	if err == nil {
		t.Fatal("want an error")
	}
	if strings.Contains(err.Error(), "topsecretvalue") {
		t.Errorf("error shows the value: %v", err)
	}
	_, err = parseEnvFlags([]string{"topsecretvalue"})
	if err == nil || strings.Contains(err.Error(), "topsecretvalue") {
		t.Errorf("a pair without = must not be echoed: %v", err)
	}
}

func TestTestCommandTakesEnvFlag(t *testing.T) {
	f := testCmd.Flags().Lookup("env")
	if f == nil || f.Shorthand != "e" {
		t.Fatalf("probe test has no -e/--env flag: %+v", f)
	}
	if err := testCmd.Flags().Set("env", "FP246_A=1"); err != nil {
		t.Fatal(err)
	}
	if err := testCmd.Flags().Set("shard", "2/3"); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = testCmd.Flags().Set("shard", "")
		_ = f.Value.(interface{ Replace([]string) error }).Replace(nil)
	}()
	env, idx, err := testEnvOptions(testCmd)
	if err != nil {
		t.Fatal(err)
	}
	if env["FP246_A"] != "1" || idx != 2 {
		t.Errorf("env = %v, shard index = %d; want FP246_A=1 and 2", env, idx)
	}
}
