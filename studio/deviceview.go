package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/deviceview"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// The shared device view (internal/deviceview) is served by a loopback WebSocket hub that Studio starts for the
// connected device, and the device pane draws it with the same component the VS Code extension uses: a click taps the
// app, a drag swipes, typing types, and a recording takes the taps. The old pane (a screenshot and widget tree per
// `device:frame` event) shows the screen and forwards nothing.
//
// Which one a connection gets is decided per connection (FP-317), by what the device is and not by how it is reached: the device view
// for a device Studio positively knows as a simulator or an emulator (connection.disposable) on a WebSocket connection, the old pane for
// every other one (a physical phone over USB or WiFi, a device of unknown kind, a connection over HTTP), with the reason in words.
// PROBE_STUDIO_DEVICE_VIEW=0 keeps the old pane everywhere, and PROBE_STUDIO_DEVICE_VIEW=1 uses the device view for every connection,
// a physical phone included, as the preview did (it has not been run on one). Any other value is the default.
//
// The hub shares the connection's agent client with test runs, so frames and test steps interleave on one connection.

const deviceViewEnv = "PROBE_STUDIO_DEVICE_VIEW"

// deviceViewReasonHTTP is what the pane says when the device view is not used because the connection is not a WebSocket one.
const deviceViewReasonHTTP = "This pane only shows the phone: a connection over HTTP (a physical phone) cannot be clicked from Studio, and it cannot be recorded here. Use a simulator or an emulator, or `probe record`."

// deviceViewReasonNotSimulator is what the pane says for a device Studio does not know as a simulator or an emulator: a physical phone
// (USB or WiFi), or a WiFi connection, whose kind nothing tells.
const deviceViewReasonNotSimulator = "This pane only shows the device: the device view (a click taps the app) is the default for a simulator or an emulator only, and Studio does not know this device as one (a physical phone, or a WiFi connection). It has not been run on a physical phone; start Studio with PROBE_STUDIO_DEVICE_VIEW=1 to use it here."

// deviceViewReasonFailed is what the pane says when the device view was chosen and its hub could not start: the old pane is used instead.
const deviceViewReasonFailed = "The device view could not start (%v): this pane only shows the device, and clicks here are not sent to the app. Disconnect and connect again to try once more."

// deviceRecordBlockHTTP is why a connection cannot be recorded from Studio: the recorder needs the WebSocket connection (see StartRecording).
const deviceRecordBlockHTTP = "This connection cannot be recorded from Studio: it is over HTTP (a physical phone), and a recording needs a WebSocket connection. Use a simulator or an emulator, or `probe record`."

// deviceViewFor says whether a connection gets the device view, and when it does not, why (for the pane to show). disposable is the
// connection's own fact: the device is positively a simulator or an emulator. reason is "" when the old pane was asked for
// (PROBE_STUDIO_DEVICE_VIEW=0): the person chose it.
func deviceViewFor(disposable bool, client probelink.ProbeClient) (use bool, reason string) {
	switch os.Getenv(deviceViewEnv) {
	case "0":
		return false, ""
	case "1":
		return true, ""
	}
	if _, ok := client.(*probelink.Client); !ok {
		return false, deviceViewReasonHTTP
	}
	if !disposable {
		return false, deviceViewReasonNotSimulator
	}
	return true, ""
}

// viewChoice is deviceViewFor for the connection as it is now. A device view that could not start stays off for the connection, with
// that reason. The caller holds a.mu (the client is swapped under it).
func (c *connection) viewChoice() (use bool, reason string) {
	if c.viewFailed != "" {
		return false, c.viewFailed
	}
	return deviceViewFor(c.disposable, c.client)
}

// recordBlockFor says why a connection on this client cannot be recorded from Studio, or "".
func recordBlockFor(client probelink.ProbeClient) string {
	if _, ok := client.(*probelink.Client); ok {
		return ""
	}
	return deviceRecordBlockHTTP
}

// deviceViewChanged is the event Studio sends when a run's reconnect (adoptClient) gave the connection another client: the pane asks
// GetDeviceView again and follows the answer (the device view or the old pane, the reason, whether the connection can be recorded).
const deviceViewChanged = "deviceview:changed"

// newDeviceViewHub makes the hub; a variable so a test can make it fail.
var newDeviceViewHub = deviceview.New

// DeviceViewInfo is what the frontend needs to connect to the hub. Token is a secret for this connection only: it
// never leaves the loopback and is not written anywhere.
type DeviceViewInfo struct {
	Enabled bool   `json:"enabled"`
	URL     string `json:"url,omitempty"`
	Token   string `json:"token,omitempty"`
	// Reason says, in one line, why this connection got the screenshot pane and not the device view (not set when the person turned it off).
	Reason string `json:"reason,omitempty"`
	// RecordBlock says why this connection cannot be recorded from Studio (a connection over HTTP); empty when it can.
	RecordBlock string `json:"recordBlock,omitempty"`
}

// deviceView is the hub running for one connection.
type deviceView struct {
	hub    *deviceview.Hub
	cancel context.CancelFunc
	done   chan struct{}
}

func (v *deviceView) stop() {
	if v == nil {
		return
	}
	v.cancel()
	_ = v.hub.Close()
	select {
	case <-v.done:
	case <-time.After(2 * time.Second):
	}
}

// liveClient is what the device view hub talks to: each call goes to the connection's client as it is then. A run that restarts the app
// swaps the connection's client (adoptClient), and a hub that kept the one it was built with would read a closed connection for good. The hub
// uses Call and Close only; the embedded client answers anything else, and Close leaves the connection to Studio, which owns it and closes it itself.
type liveClient struct {
	probelink.ProbeClient
	current func() probelink.ProbeClient
}

func (l liveClient) Call(ctx context.Context, method string, params any) (json.RawMessage, error) {
	return l.current().Call(ctx, method, params)
}

func (liveClient) Close() error { return nil }

// GetDeviceView starts (once per connection) the device view hub for the connected device and returns its address.
// For a connection that does not get the device view it returns {enabled:false} (with the reason) and starts nothing,
// and the frontend keeps using the old frame loop. A hub that cannot start is not an error either: the old frame loop
// is started in its place (startFrameSource had left it off for the view), and the answer is {enabled:false} with that reason.
func (a *App) GetDeviceView() (DeviceViewInfo, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	conn := a.conn
	if conn == nil {
		return DeviceViewInfo{}, errNotConnected
	}
	block := recordBlockFor(conn.client)
	if use, reason := conn.viewChoice(); !use {
		return DeviceViewInfo{Reason: reason, RecordBlock: block}, nil
	}
	if conn.view == nil {
		hub, err := newDeviceViewHub(deviceview.Options{
			Agent:  deviceview.NewProbeAgent(liveClient{ProbeClient: conn.client, current: func() probelink.ProbeClient { return a.clientOf(conn) }}),
			Device: deviceview.DeviceInfo{ID: conn.deviceID, Platform: conn.platformName(), Name: conn.deviceName},
			// Input is on: the pane lets the user tap, swipe and type in the app. ExtraOrigins is only set in headless mode.
			ViewOnly:     false,
			ExtraOrigins: a.viewOrigins,
		})
		if err != nil {
			conn.viewFailed = fmt.Sprintf(deviceViewReasonFailed, err)
			a.startStreamLoopLocked(conn)
			return DeviceViewInfo{Reason: conn.viewFailed, RecordBlock: block}, nil
		}
		ctx, cancel := context.WithCancel(context.Background())
		v := &deviceView{hub: hub, cancel: cancel, done: make(chan struct{})}
		go func() {
			defer close(v.done)
			_ = hub.Run(ctx)
		}()
		conn.view = v
	}
	return DeviceViewInfo{Enabled: true, URL: conn.view.hub.URL(), Token: conn.view.hub.Token(), RecordBlock: block}, nil
}

// startStreamLoopLocked starts the old capture loop on the connection's client, in place of whatever its stream was (nothing, when the
// device view had been chosen). The caller holds a.mu.
func (a *App) startStreamLoopLocked(conn *connection) {
	if conn.streamCancel != nil {
		conn.streamCancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	conn.streamCancel, conn.streamDone = cancel, done
	go a.streamLoop(ctx, done, conn.client)
}
