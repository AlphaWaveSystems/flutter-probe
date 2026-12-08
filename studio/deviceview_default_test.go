package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/deviceview"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// FP-317: the device view (a click taps the app, and a recording takes it) is the default for a simulator or an emulator, and only for one.
// What decides is the kind of the device, not the kind of the connection: Connect and ConnectWiFi dial every device over a WebSocket, a
// physical phone included, so "it is a WebSocket connection" says nothing about the device.

// usbShape is the connection Connect makes for a device of the list: the fields it sets that the choice reads (the device's own facts).
func usbShape(dev device.Device, client probelink.ProbeClient) *connection {
	return &connection{client: client, deviceID: dev.ID, deviceName: dev.Name, platform: dev.Platform, disposable: dev.Disposable()}
}

// wifiShape is the connection ConnectWiFi makes: the platform is not known, and nothing says the device is a simulator.
func wifiShape(client probelink.ProbeClient) *connection {
	return &connection{client: client, deviceID: "192.168.1.20:48686", deviceName: "WiFi 192.168.1.20", wifiAddr: wifiAddress("192.168.1.20", 48686),
		platform: device.PlatformIOS, platformUnknown: true}
}

// The devices as the device list reports them (see device.Device.Disposable).
var (
	iosSimulator    = device.Device{ID: "4C1B6E9A-0000-4000-8000-000000000001", Name: "iPhone 16", Platform: device.PlatformIOS, State: "online"}
	androidEmulator = device.Device{ID: "emulator-5554", Name: "Pixel 8 API 35", Platform: device.PlatformAndroid, State: "online"}
	usbAndroidPhone = device.Device{ID: "R58M12ABCDE", Name: "Pixel 8", Platform: device.PlatformAndroid, State: "online"}
	usbIPhone       = device.Device{ID: "00008110-000A1234ABCD801E", Name: "Physical iOS Device", Platform: device.PlatformIOS, State: "online", Transport: "usb"}
)

// Every shape Connect and ConnectWiFi make, each on a real WebSocket client (as they all are), for each value of the variable, through the three
// places that use the choice: the frame source Connect starts, GetDeviceView, and the reason the pane is handed.
func TestTheDeviceViewIsTheDefaultOnlyForASimulatorOrAnEmulator(t *testing.T) {
	old := streamErrorBackoff
	streamErrorBackoff = time.Millisecond
	defer func() { streamErrorBackoff = old }()
	shapes := []struct {
		name      string
		make      func(c probelink.ProbeClient) *connection
		simulator bool
	}{
		{"an iOS simulator", func(c probelink.ProbeClient) *connection { return usbShape(iosSimulator, c) }, true},
		{"an Android emulator", func(c probelink.ProbeClient) *connection { return usbShape(androidEmulator, c) }, true},
		{"a physical Android phone over USB (adb forward)", func(c probelink.ProbeClient) *connection { return usbShape(usbAndroidPhone, c) }, false},
		{"a physical iPhone over USB (iproxy)", func(c probelink.ProbeClient) *connection { return usbShape(usbIPhone, c) }, false},
		{"a WiFi connection (kind unknown)", wifiShape, false},
	}
	for _, env := range []string{"", "0", "1", "true"} {
		for _, s := range shapes {
			t.Run(s.name+", "+deviceViewEnv+"="+env, func(t *testing.T) {
				t.Setenv(deviceViewEnv, env)
				wantUse := env == "1" || (env != "0" && s.simulator)
				wantReason := ""
				if !wantUse && env != "0" {
					wantReason = deviceViewReasonNotSimulator
				}
				agent := newFakeAgent(t)
				conn := s.make(agent.dial(t))
				a := &App{ctx: context.Background()}
				a.conn = conn
				ctx, cancel := context.WithCancel(context.Background())
				done := make(chan struct{})
				conn.streamCancel, conn.streamDone = cancel, done
				defer stopConnection(conn)

				// The frame source, as Connect starts it.
				a.startFrameSource(ctx, done, conn)
				if wantUse {
					select {
					case <-done:
					default:
						t.Fatal("the screenshot loop was started for a connection that gets the device view")
					}
				} else {
					deadline := time.Now().Add(5 * time.Second)
					for agent.asked(probelink.MethodScreenshot) == 0 && time.Now().Before(deadline) {
						time.Sleep(5 * time.Millisecond)
					}
					if agent.asked(probelink.MethodScreenshot) == 0 {
						t.Fatal("no screenshot loop runs for a connection that does not get the device view: the pane would stay empty")
					}
				}

				info, err := a.GetDeviceView()
				if err != nil {
					t.Fatal(err)
				}
				if info.Enabled != wantUse || info.Reason != wantReason {
					t.Errorf("GetDeviceView = enabled %v, reason %q; want enabled %v, reason %q", info.Enabled, info.Reason, wantUse, wantReason)
				}
				if (conn.view != nil) != wantUse {
					t.Errorf("a hub runs: %v, want %v", conn.view != nil, wantUse)
				}
				if info.RecordBlock != "" {
					t.Errorf("a WebSocket connection can be recorded, yet RecordBlock = %q", info.RecordBlock)
				}
			})
		}
	}
}

// The reason a physical or unknown device gets says how to force the view, and that it was not run there.
func TestTheReasonForAPhysicalDeviceSaysHowToForceTheView(t *testing.T) {
	for _, want := range []string{"simulator or an emulator", deviceViewEnv + "=1", "has not been run on a physical phone"} {
		if !strings.Contains(deviceViewReasonNotSimulator, want) {
			t.Errorf("the reason does not say %q: %s", want, deviceViewReasonNotSimulator)
		}
	}
}

// A client that is not a WebSocket one (a run's reconnect over HTTP) is never clicked by default, whatever the device, and cannot be recorded.
func TestAConnectionOverHTTPGetsTheOldPaneAndCannotBeRecorded(t *testing.T) {
	http := &probelink.HTTPClient{}
	for _, c := range []struct {
		name   string
		env    string
		conn   *connection
		use    bool
		reason string
	}{
		{"a simulator over HTTP by default", "", usbShape(iosSimulator, http), false, deviceViewReasonHTTP},
		{"a physical phone over HTTP by default", "", usbShape(usbIPhone, http), false, deviceViewReasonHTTP},
		{"another value is the default", "yes", usbShape(usbIPhone, http), false, deviceViewReasonHTTP},
		{"turned off: no reason (the person chose it)", "0", usbShape(usbIPhone, http), false, ""},
		{"forced on: the view for every connection, as the preview did", "1", usbShape(usbIPhone, http), true, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Setenv(deviceViewEnv, c.env)
			use, reason := c.conn.viewChoice()
			if use != c.use || reason != c.reason {
				t.Errorf("use %v, reason %q; want %v, %q", use, reason, c.use, c.reason)
			}
			if got := recordBlockFor(c.conn.client); got != deviceRecordBlockHTTP {
				t.Errorf("record block = %q", got)
			}
		})
	}
	t.Setenv(deviceViewEnv, "")
	a := &App{}
	a.conn = usbShape(usbIPhone, http)
	info, err := a.GetDeviceView()
	if err != nil {
		t.Fatal(err)
	}
	if info.Enabled || info.URL != "" || info.Token != "" || info.Reason != deviceViewReasonHTTP || info.RecordBlock != deviceRecordBlockHTTP {
		t.Errorf("info = %+v", info)
	}
	if a.conn.view != nil {
		t.Error("a hub was started")
	}
}

func TestGetDeviceViewStartsNothingWhenItIsTurnedOff(t *testing.T) {
	t.Setenv(deviceViewEnv, "0")
	a := &App{}
	a.conn = usbShape(iosSimulator, &probelink.Client{})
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

// ---- a run's reconnect (adoptClient): one frame source, and the pane is told ----

// hubListens says whether the device view hub at a ws:// address still accepts connections.
func hubListens(url string) bool {
	addr := strings.TrimPrefix(strings.TrimSuffix(url, "/device/v1"), "ws://")
	c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
	if err != nil {
		return false
	}
	c.Close()
	return true
}

// sawEvent waits for an event of that name on the app's hub.
func sawEvent(ch chan hubEvent, name string) bool {
	deadline := time.After(3 * time.Second)
	for {
		select {
		case e := <-ch:
			if e.Name == name {
				return true
			}
		case <-deadline:
			return false
		}
	}
}

// A simulator with the device view on whose run reconnects with a client that is not a WebSocket one: the hub stops, the screenshot loop is
// the one frame source, the pane is told, and its next question gets the reason and that the connection cannot be recorded.
func TestAdoptingAClientThatLosesTheDeviceViewStopsTheHubAndTellsThePane(t *testing.T) {
	t.Setenv(deviceViewEnv, "")
	agent := newFakeAgent(t)
	conn := usbShape(iosSimulator, agent.dial(t))
	a := &App{ctx: context.Background(), hub: newEventHub()}
	a.conn = conn
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	conn.streamCancel, conn.streamDone = cancel, done
	a.startFrameSource(ctx, done, conn)
	info, err := a.GetDeviceView()
	if err != nil || !info.Enabled {
		t.Fatalf("info %+v, err %v", info, err)
	}
	events, unsub := a.hub.subscribe()
	defer unsub()

	nc := &closeFake{frameFake: frameFake{shot: []byte("new")}}
	a.adoptClient(conn, nc)
	defer stopConnection(conn)

	if !sawEvent(events, deviceViewChanged) {
		t.Error("the pane was not told that the connection's client changed")
	}
	a.mu.Lock()
	view := conn.view
	a.mu.Unlock()
	if view != nil {
		t.Error("the hub is still the connection's view")
	}
	deadline := time.Now().Add(3 * time.Second)
	for hubListens(info.URL) && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if hubListens(info.URL) {
		t.Error("the hub still listens: two frame sources run")
	}
	deadline = time.Now().Add(3 * time.Second)
	for nc.callCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if nc.callCount() == 0 {
		t.Error("no screenshot loop runs on the new client")
	}
	after, err := a.GetDeviceView()
	if err != nil {
		t.Fatal(err)
	}
	if after.Enabled || after.Reason != deviceViewReasonHTTP || after.RecordBlock != deviceRecordBlockHTTP {
		t.Errorf("after the reconnect GetDeviceView = %+v", after)
	}
	if conn.view != nil {
		t.Error("asking again started a hub")
	}
}

// PROBE_STUDIO_DEVICE_VIEW=1 on a physical phone whose run reconnects over HTTP: the view stays (it was forced), its hub is the one frame
// source (no screenshot loop next to it), and the pane is told, so Record goes off with the reason.
func TestAdoptingAClientWithTheViewForcedKeepsTheHubAsTheOnlyFrameSource(t *testing.T) {
	t.Setenv(deviceViewEnv, "1")
	agent := newFakeAgent(t)
	conn := usbShape(usbAndroidPhone, agent.dial(t))
	a := &App{ctx: context.Background(), hub: newEventHub()}
	a.conn = conn
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	conn.streamCancel, conn.streamDone = cancel, done
	a.startFrameSource(ctx, done, conn)
	info, err := a.GetDeviceView()
	if err != nil || !info.Enabled || info.RecordBlock != "" {
		t.Fatalf("info %+v, err %v", info, err)
	}
	events, unsub := a.hub.subscribe()
	defer unsub()

	nc := &closeFake{frameFake: frameFake{shot: []byte("new")}}
	a.adoptClient(conn, nc)
	defer stopConnection(conn)

	if !sawEvent(events, deviceViewChanged) {
		t.Error("the pane was not told that the connection's client changed")
	}
	select {
	case <-conn.streamDone:
	default:
		t.Error("a screenshot loop was started next to the hub")
	}
	time.Sleep(50 * time.Millisecond)
	if nc.callCount() != 0 {
		t.Errorf("the screenshot loop captured %d times next to the hub", nc.callCount())
	}
	after, err := a.GetDeviceView()
	if err != nil {
		t.Fatal(err)
	}
	if !after.Enabled || after.URL != info.URL || after.Token != info.Token {
		t.Errorf("the forced view did not stay on its hub: %+v", after)
	}
	if after.RecordBlock != deviceRecordBlockHTTP {
		t.Errorf("RecordBlock = %q: Record would stay on for a connection that cannot be recorded", after.RecordBlock)
	}
}

// A physical phone (the old pane) whose run reconnects on another WebSocket client: the loop moves to the new client, and the pane is told.
func TestAdoptingAClientOnTheOldPaneMovesTheLoopAndTellsThePane(t *testing.T) {
	t.Setenv(deviceViewEnv, "")
	old := streamErrorBackoff
	streamErrorBackoff = time.Millisecond
	defer func() { streamErrorBackoff = old }()
	agent1, agent2 := newFakeAgent(t), newFakeAgent(t)
	conn := usbShape(usbIPhone, agent1.dial(t))
	a := &App{ctx: context.Background(), hub: newEventHub()}
	a.conn = conn
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	conn.streamCancel, conn.streamDone = cancel, done
	a.startFrameSource(ctx, done, conn)
	events, unsub := a.hub.subscribe()
	defer unsub()

	a.adoptClient(conn, agent2.dial(t))
	defer stopConnection(conn)
	if !sawEvent(events, deviceViewChanged) {
		t.Error("the pane was not told that the connection's client changed")
	}
	deadline := time.Now().Add(5 * time.Second)
	for agent2.asked(probelink.MethodScreenshot) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if agent2.asked(probelink.MethodScreenshot) == 0 {
		t.Error("no screenshot loop runs on the new client")
	}
	if conn.view != nil {
		t.Error("a hub was started for a physical phone")
	}
}

// ---- a device view that cannot start ----

// The hub cannot start (its listener, its token): the answer is not an error the pane can only log. The screenshot loop, which Connect left
// off for the view, is started, and the pane gets the reason.
func TestADeviceViewThatCannotStartFallsBackToTheScreenshotLoopWithAReason(t *testing.T) {
	t.Setenv(deviceViewEnv, "")
	oldBackoff := streamErrorBackoff
	streamErrorBackoff = time.Millisecond
	defer func() { streamErrorBackoff = oldBackoff }()
	oldNew := newDeviceViewHub
	starts := 0
	newDeviceViewHub = func(deviceview.Options) (*deviceview.Hub, error) {
		starts++
		return nil, errors.New("listen tcp4 127.0.0.1:0: no free port")
	}
	defer func() { newDeviceViewHub = oldNew }()

	agent := newFakeAgent(t)
	conn := usbShape(androidEmulator, agent.dial(t))
	a := &App{ctx: context.Background()}
	a.conn = conn
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	conn.streamCancel, conn.streamDone = cancel, done
	defer func() { stopConnection(conn) }()
	a.startFrameSource(ctx, done, conn)
	if agent.asked(probelink.MethodScreenshot) != 0 {
		t.Fatal("the screenshot loop ran before the view failed")
	}

	info, err := a.GetDeviceView()
	if err != nil {
		t.Fatalf("a hub that cannot start is an error for the pane: %v", err)
	}
	if info.Enabled || !strings.Contains(info.Reason, "could not start") || !strings.Contains(info.Reason, "no free port") {
		t.Errorf("info = %+v", info)
	}
	deadline := time.Now().Add(5 * time.Second)
	for agent.asked(probelink.MethodScreenshot) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if agent.asked(probelink.MethodScreenshot) == 0 {
		t.Fatal("no screenshot loop was started: the pane stays empty")
	}

	// Asking again does not try the hub again or start a second loop: the connection keeps the old pane, with the same reason.
	a.mu.Lock()
	loop := conn.streamDone
	a.mu.Unlock()
	again, err := a.GetDeviceView()
	if err != nil || again.Enabled || again.Reason != info.Reason {
		t.Errorf("again = %+v, err %v", again, err)
	}
	a.mu.Lock()
	same := conn.streamDone == loop
	a.mu.Unlock()
	if starts != 1 || !same {
		t.Errorf("the hub was tried %d times and the loop replaced: %v", starts, !same)
	}
}

// When Studio cannot say why a connection cannot be recorded (GetDeviceView failed, so the pane has no recordBlock and Record stays on), Record is still
// safe: StartRecording does not look at the pane. It reads the connection's own client and refuses one that is not a WebSocket client, with the reason,
// before anything is recorded; and a recording is the agent's events on that WebSocket client, not the frames of the pane, so a pane with no source
// has no effect on it. (planPane in pane-source.ts leaves recordBlock empty when the call failed; pane-source.test.ts pins that.)
func TestStartRecordingOverHTTPIsRefusedWhateverThePaneKnows(t *testing.T) {
	a := &App{}
	a.conn = usbShape(usbIPhone, &probelink.HTTPClient{})
	err := a.StartRecording()
	if err == nil || !strings.Contains(err.Error(), "recording requires a WebSocket connection") {
		t.Fatalf("StartRecording over HTTP: %v", err)
	}
	if a.conn.view != nil {
		t.Error("a hub was started")
	}
	if a.recActive || a.recHandler != nil || a.recClient != nil {
		t.Error("a recording was started")
	}
}

// A recording on a phone over USB (a WebSocket client) whose run restarts the app and reconnects over HTTP (a physical device uses HTTP after a
// restart): there are no notifications on the new client, so the recording cannot go on. It ends, the handler comes off the old client, what was
// recorded is kept for the window's StopRecording, and the window is told.
func TestARecordingEndsWhenTheRestartReconnectsOverHTTP(t *testing.T) {
	agent := newFakeAgent(t)
	c1 := agent.dial(t)
	a := &App{hub: newEventHub()}
	nc := &runFake{}
	conn := &connection{client: c1, cfg: &config.Config{}}
	a.conn = conn
	handler := func(string, json.RawMessage) {}
	a.recActive, a.recHandler, a.recClient = true, handler, c1
	a.recLines = []string{`tap "Login"`}
	c1.SetOnNotify(handler)
	events, unsub := a.hub.subscribe()
	defer unsub()

	a.carryRecording(c1, nc)

	if a.recActive || a.recHandler != nil || a.recClient != nil {
		t.Error("the recording is still active after the connection moved to a client that cannot record")
	}
	if c1.NotifyHandler() != nil {
		t.Error("the recorder's handler is still on the old client")
	}
	var reason any
	for deadline := time.After(3 * time.Second); reason == nil; {
		select {
		case e := <-events:
			if e.Name == recorderEnded && len(e.Data) == 1 {
				reason = e.Data[0]
			}
		case <-deadline:
			t.Fatal("the window was not told that the recording ended")
		}
	}
	if reason != recordEndedHTTP {
		t.Errorf("reason %v, want %q", reason, recordEndedHTTP)
	}
	a.mu.Lock()
	conn.client = nc
	a.mu.Unlock()
	script, err := a.StopRecording()
	if err != nil || !strings.Contains(script, `tap "Login"`) {
		t.Errorf("what was recorded so far was not kept: %q, %v", script, err)
	}
	if again, err := a.StopRecording(); err != nil || strings.TrimSpace(again) != "" {
		t.Errorf("a second Stop returned %q, %v: the steps are handed over once", again, err)
	}
}

func TestNoRecordingMeansAnHTTPReconnectTellsTheWindowNothing(t *testing.T) {
	agent := newFakeAgent(t)
	c1 := agent.dial(t)
	a := &App{hub: newEventHub()}
	events, unsub := a.hub.subscribe()
	defer unsub()
	a.carryRecording(c1, &runFake{})
	if sawEventQuick(events, recorderEnded) {
		t.Error("the window was told a recording ended when none was on")
	}
}

func sawEventQuick(ch chan hubEvent, name string) bool {
	deadline := time.After(100 * time.Millisecond)
	for {
		select {
		case e := <-ch:
			if e.Name == name {
				return true
			}
		case <-deadline:
			return false
		}
	}
}
