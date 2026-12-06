package main

import (
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-317: the device view (a click taps the app, and a recording takes it) is the default for a simulator or an emulator, and the screenshot pane,
// which forwards nothing, is for a connection that cannot be clicked from Studio, with the reason in words.

func TestTheDeviceViewIsChosenPerConnection(t *testing.T) {
	ws := &probelink.Client{}
	http := &probelink.HTTPClient{}
	for _, c := range []struct {
		name   string
		env    string
		client probelink.ProbeClient
		use    bool
		reason bool
	}{
		{"a simulator or an emulator (a WebSocket connection) by default", "", ws, true, false},
		{"a physical phone over HTTP by default: the old pane, with the reason", "", http, false, true},
		{"turned off: the old pane everywhere, and no reason (the person chose it)", "0", ws, false, false},
		{"turned off, a phone over HTTP: no reason either", "0", http, false, false},
		{"forced on: the device view for every connection, as the preview did", "1", http, true, false},
		{"forced on, a WebSocket connection", "1", ws, true, false},
		{"any other value is the default", "yes", ws, true, false},
		{"any other value, a phone over HTTP", "yes", http, false, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(deviceViewEnv, c.env)
			use, reason := deviceViewFor(c.client)
			if use != c.use {
				t.Errorf("use = %v, want %v", use, c.use)
			}
			if (reason != "") != c.reason {
				t.Errorf("reason = %q, want a reason: %v", reason, c.reason)
			}
		})
	}
	t.Setenv(deviceViewEnv, "")
	if _, reason := deviceViewFor(http); reason != deviceViewReasonHTTP {
		t.Errorf("the reason is %q", reason)
	}
}

// GetDeviceView answers {enabled:false, reason} for a connection that does not get the view, and starts no hub.
func TestGetDeviceViewSaysWhyAPhoneOverHTTPGetsTheOldPane(t *testing.T) {
	t.Setenv(deviceViewEnv, "")
	a := &App{}
	a.conn = &connection{client: &probelink.HTTPClient{}}
	info, err := a.GetDeviceView()
	if err != nil {
		t.Fatal(err)
	}
	if info.Enabled || info.URL != "" || info.Token != "" || info.Reason != deviceViewReasonHTTP {
		t.Errorf("info = %+v", info)
	}
	if a.conn.view != nil {
		t.Error("a hub was started")
	}
}

func TestGetDeviceViewStartsNothingWhenItIsTurnedOff(t *testing.T) {
	t.Setenv(deviceViewEnv, "0")
	a := &App{}
	a.conn = &connection{client: &probelink.Client{}}
	info, err := a.GetDeviceView()
	if err != nil || info.Enabled || info.Reason != "" || a.conn.view != nil {
		t.Errorf("info = %+v, err = %v, view = %v", info, err, a.conn.view)
	}
}

func TestGetDeviceViewWithNoConnectionIsTheNotConnectedError(t *testing.T) {
	a := &App{}
	if _, err := a.GetDeviceView(); err != errNotConnected {
		t.Errorf("err = %v", err)
	}
}
