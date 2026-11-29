package cli

import "testing"

func TestIDEServeIsTheEditorTransport(t *testing.T) {
	if !isIDEServe([]string{"ide", "serve"}) {
		t.Fatal("probe ide serve must be recognized, so that its stdio gets no update notice or check")
	}
	if isIDEServe([]string{"lint"}) || isIDEServe([]string{"ide"}) {
		t.Fatal("only probe ide serve is the editor transport")
	}
}
