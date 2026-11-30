package main

import (
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/grandcat/zeroconf"
)

// A phone found on the network is told to the window through App.emit, the one place that knows how to reach it: the Wails runtime in the desktop
// app, the pages of a browser in headless mode, nothing before either is up. Discovery used to call the Wails runtime itself, and in a headless Studio
// (which has no Wails runtime) the first phone found on the network ended the process with "An invalid context was passed".

type sentEvent struct {
	name string
	data []interface{}
}

func recordEvents() (func(string, ...interface{}), func() []sentEvent) {
	var got []sentEvent
	return func(name string, data ...interface{}) { got = append(got, sentEvent{name, data}) }, func() []sentEvent { return got }
}

func pumpEntries(d *wifiDiscovery, emit func(string, ...interface{}), entries ...*zeroconf.ServiceEntry) {
	ch := make(chan *zeroconf.ServiceEntry, len(entries))
	for _, e := range entries {
		ch <- e
	}
	close(ch)
	d.pump(ch, emit) // returns when the channel is closed and drained
}

func TestPumpSendsEachNewPhoneOnceAsAWifiDeviceFoundEvent(t *testing.T) {
	emit, events := recordEvents()
	d := newWiFiDiscovery()
	pumpEntries(d, emit,
		announce("iOS device", 48686, []string{"10.0.0.2"}, nil, "version=0.29.0"),
		announce("iOS device", 48686, []string{"10.0.0.2"}, nil, "version=0.29.0"), // the same phone announced again
		announce("Android device", 48692, []string{"10.0.0.3"}, nil),
	)
	got := events()
	if len(got) != 2 {
		t.Fatalf("%d events, want 2 (one per phone): %+v", len(got), got)
	}
	for i, want := range []WiFiDevice{{Name: "iOS device", Host: "10.0.0.2", Port: 48686, Version: "0.29.0"}, {Name: "Android device", Host: "10.0.0.3", Port: 48692}} {
		if got[i].name != "wifi:device-found" {
			t.Errorf("event %d is named %q, want wifi:device-found", i, got[i].name)
		}
		if len(got[i].data) != 1 || got[i].data[0] != want {
			t.Errorf("event %d carries %+v, want %+v", i, got[i].data, want)
		}
	}
}

func TestPumpSendsNothingForWhatCannotBeDialed(t *testing.T) {
	emit, events := recordEvents()
	pumpEntries(newWiFiDiscovery(), emit,
		announce("no address", 48686, nil, nil),
		announce("loopback", 48686, []string{"127.0.0.1"}, nil),
		announce("bad port", 0, []string{"10.0.0.4"}, nil),
	)
	if got := events(); len(got) != 0 {
		t.Fatalf("events for entries that cannot be dialed: %+v", got)
	}
}

// In a headless Studio there is no Wails runtime: App.emit must hand the event to the pages and must not touch the runtime.
func TestAPhoneFoundInAHeadlessStudioReachesThePageAndDoesNotEndTheProcess(t *testing.T) {
	a := &App{hub: newEventHub(), wifi: newWiFiDiscovery()} // no Wails context, as in headless mode
	events, unsubscribe := a.hub.subscribe()
	defer unsubscribe()
	ch := make(chan *zeroconf.ServiceEntry, 1)
	ch <- announce("iOS device", 48686, []string{"10.0.0.2"}, nil, "version=0.29.0")
	close(ch)
	a.wifi.pump(ch, a.emit)
	select {
	case ev := <-events:
		if ev.Name != "wifi:device-found" {
			t.Fatalf("the page got %q, want wifi:device-found", ev.Name)
		}
		if len(ev.Data) != 1 || ev.Data[0] != (WiFiDevice{Name: "iOS device", Host: "10.0.0.2", Port: 48686, Version: "0.29.0"}) {
			t.Fatalf("the page got %+v", ev.Data)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("the page was not told about the phone")
	}
}

// Only App.emit may call the Wails runtime to send an event. A second call site, anywhere in the package, is the same bug again.
func TestOnlyAppEmitCallsTheWailsRuntimeToSendAnEvent(t *testing.T) {
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var sites []string
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		b, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(b), "\n") {
			trimmed := strings.TrimSpace(line)
			if strings.HasPrefix(trimmed, "//") {
				continue
			}
			if strings.Contains(line, "wailsruntime.EventsEmit(") || strings.Contains(line, "runtime.EventsEmit(") {
				sites = append(sites, name+":"+strconv.Itoa(i+1))
			}
		}
	}
	if len(sites) != 1 || !strings.HasPrefix(sites[0], "app.go:") {
		t.Fatalf("the Wails runtime is called to send an event at %v; only App.emit in app.go may do it", sites)
	}
}
