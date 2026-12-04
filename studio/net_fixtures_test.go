package main

import (
	"strings"
	"testing"
)

// Secret-shaped values, built from pieces so no credential literal is in the source. The redactor's own tests keep their own copy, in
// internal/netredact.
const (
	netToken  = "gh" + "p_" + "abcdefghijklmnopqrstuvwxyz0123456789"
	netAnt    = "sk" + "-ant-" + "api03-abcdefghijklmnopqrstuv"
	netPlain  = "hunter2-Xk9pq" // a secret with no shape: only its position or its name says it is one (short, so no shape rule catches it)
	netEmail  = "jane.doe@example.com"
	netHome   = "/Users/alice/project"
	netPEMKey = "-----BEGIN PRIVATE " + "KEY-----\nMIIEvQIBADANBgkqhkiG9w0BAQEFAASC\n-----END PRIVATE " + "KEY-----"
)

const netJWTHS256 = "eyJ" + "hbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9." + "eyJzdWIiOiIxMjM0NTY3ODkwIiwibmFtZSI6IkpvaG4ifQ." + "SflKxwRJSMeKKF2QT4fwpMeJf36POk6yJV_adQssw5c"

func mustNotContain(t *testing.T, what, got string, bad ...string) {
	t.Helper()
	for _, b := range bad {
		if b != "" && strings.Contains(got, b) {
			t.Errorf("%s: %q is in %q", what, b, got)
		}
	}
}
