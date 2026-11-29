package ide

import (
	"bytes"
	"context"
	"encoding/json"
	"sort"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// serveLines runs Serve over input and returns each response line, decoded.
func serveLines(t *testing.T, input string) []map[string]any {
	t.Helper()
	var out bytes.Buffer
	if err := Serve(strings.NewReader(input), &out); err != nil {
		t.Fatalf("Serve returned %v; it returns nil when its input ends", err)
	}
	var got []map[string]any
	for _, line := range strings.Split(out.String(), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("a response line is not JSON: %q: %v", line, err)
		}
		got = append(got, m)
	}
	return got
}

// errorOf returns the error object of a response, or nil when it has none.
func errorOf(m map[string]any) map[string]any {
	e, _ := m["error"].(map[string]any)
	return e
}

// useDevices makes list_devices answer with devs, or fail with err, until the test ends.
func useDevices(t *testing.T, devs []device.Device, err error) {
	t.Helper()
	old := listDevicesFn
	listDevicesFn = func(context.Context) ([]device.Device, error) { return devs, err }
	t.Cleanup(func() { listDevicesFn = old })
}

const listRequest = `{"jsonrpc":"2.0","id":7,"method":"list_devices"}` + "\n"

func TestOneRequestGetsOneAnswer(t *testing.T) {
	useDevices(t, []device.Device{{ID: "emulator-5554", Name: "Pixel 7", Platform: device.PlatformAndroid, State: "online"}}, nil)
	got := serveLines(t, listRequest)
	if len(got) != 1 {
		t.Fatalf("got %d responses to one request, want 1: %v", len(got), got)
	}
	if got[0]["id"] != float64(7) || got[0]["jsonrpc"] != "2.0" || errorOf(got[0]) != nil {
		t.Fatalf("response %v: want id 7, jsonrpc 2.0 and no error", got[0])
	}
	res, _ := got[0]["result"].(map[string]any)
	devs, _ := res["devices"].([]any)
	if len(devs) != 1 || devs[0].(map[string]any)["id"] != "emulator-5554" {
		t.Fatalf("devices %v: want the one emulator", res)
	}
}

func TestAMalformedLineIsAnsweredAndReadingContinues(t *testing.T) {
	useDevices(t, nil, nil)
	got := serveLines(t, "this is not json\n"+listRequest)
	if len(got) != 2 {
		t.Fatalf("got %d responses, want 2: %v", len(got), got)
	}
	if got[0]["id"] != nil || errorOf(got[0])["code"] != float64(-32700) {
		t.Errorf("first response %v: want a parse error with a null id", got[0])
	}
	if got[1]["id"] != float64(7) || errorOf(got[1]) != nil {
		t.Errorf("second response %v: want the answer to the request after the bad line", got[1])
	}
}

func TestANotificationIsNotAnswered(t *testing.T) {
	useDevices(t, nil, nil)
	if got := serveLines(t, `{"jsonrpc":"2.0","method":"list_devices"}`+"\n"); len(got) != 0 {
		t.Fatalf("a notification got %d responses, want none: %v", len(got), got)
	}
}

func TestInvalidRequestsAreRefused(t *testing.T) {
	useDevices(t, nil, nil)
	cases := []struct {
		name string
		line string
		id   any
		code float64
	}{
		{"an array is not a request", `[1,2]`, nil, -32600},
		{"null is not a request", `null`, nil, -32600},
		{"an object is not an id", `{"jsonrpc":"2.0","id":{"x":1},"method":"list_devices"}`, nil, -32600},
		{"the version must be 2.0", `{"jsonrpc":"1.0","id":1,"method":"list_devices"}`, float64(1), -32600},
		{"a request needs a method", `{"jsonrpc":"2.0","id":2}`, float64(2), -32600},
		{"an unknown method is refused", `{"jsonrpc":"2.0","id":3,"method":"shutdown_device"}`, float64(3), -32601},
		{"lint_text needs params", `{"jsonrpc":"2.0","id":4,"method":"lint_text"}`, float64(4), -32602},
		{"params must be an object", `{"jsonrpc":"2.0","id":5,"method":"lint_text","params":[1]}`, float64(5), -32602},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := serveLines(t, c.line+"\n")
			if len(got) != 1 {
				t.Fatalf("got %d responses, want 1: %v", len(got), got)
			}
			if got[0]["id"] != c.id {
				t.Errorf("id %v, want %v", got[0]["id"], c.id)
			}
			if errorOf(got[0])["code"] != c.code {
				t.Errorf("error %v, want code %v", errorOf(got[0]), c.code)
			}
		})
	}
}

func TestAnOversizeLineIsRefusedAndReadingContinues(t *testing.T) {
	useDevices(t, nil, nil)
	big := `{"jsonrpc":"2.0","id":1,"method":"lint_text","params":{"text":"` + strings.Repeat("a", maxRequestBytes) + `"}}`
	got := serveLines(t, big+"\n"+listRequest)
	if len(got) != 2 {
		t.Fatalf("got %d responses, want 2: %v", len(got), got)
	}
	if got[0]["id"] != nil || errorOf(got[0])["code"] != float64(-32600) {
		t.Errorf("first response %v: want an invalid-request error with a null id", got[0])
	}
	if got[1]["id"] != float64(7) || errorOf(got[1]) != nil {
		t.Errorf("second response %v: want the answer to the request after the long line", got[1])
	}
}

func TestALastLineWithoutANewlineIsAnswered(t *testing.T) {
	useDevices(t, nil, nil)
	got := serveLines(t, strings.TrimSuffix(listRequest, "\n"))
	if len(got) != 1 || got[0]["id"] != float64(7) {
		t.Fatalf("got %v: want the one answer to the request without its newline", got)
	}
}

func TestEndOfInputEndsWithoutAnAnswer(t *testing.T) {
	if got := serveLines(t, ""); len(got) != 0 {
		t.Fatalf("empty input got %v, want no responses", got)
	}
	if got := serveLines(t, "\n  \n\t\n"); len(got) != 0 {
		t.Fatalf("blank lines got %v, want no responses", got)
	}
}

// TestMethodsAreTheDocumentedSet lists the surface on purpose: adding a method changes this list, and that change is what a
// reviewer reads.
func TestMethodsAreTheDocumentedSet(t *testing.T) {
	want := []string{"lint_text", "list_devices"}
	var have []string
	for _, m := range methods {
		have = append(have, m.name)
		if strings.TrimSpace(m.summary) == "" || len(m.touches) == 0 {
			t.Errorf("method %s needs a summary and a statement of what it touches", m.name)
		}
	}
	sort.Strings(have)
	if strings.Join(have, ",") != strings.Join(want, ",") {
		t.Fatalf("methods are %v, want exactly %v: a new method goes into this list in the same change", have, want)
	}
}

// TestMethodsAreReadOnly is a guard on the names, not a proof about the code: a method that changes something has a verb in its
// name that this list catches, and the run functions are still read in review.
func TestMethodsAreReadOnly(t *testing.T) {
	banned := []string{"run", "start", "stop", "shutdown", "clear", "install", "tap", "type", "write", "delete", "reset", "kill", "set", "confirm", "answer", "launch", "open"}
	for _, m := range methods {
		for _, word := range banned {
			if strings.Contains(m.name, word) {
				t.Errorf("method %s has %q in its name: this transport's methods only read", m.name, word)
			}
		}
	}
}
