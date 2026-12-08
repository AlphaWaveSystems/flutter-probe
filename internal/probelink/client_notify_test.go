package probelink

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// notifyServer is an agent that sends notifications to the client that connects, as fast as it can, for [n] milliseconds.
func notifyServer(t *testing.T, n int) (port int) {
	t.Helper()
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	mux := http.NewServeMux()
	mux.HandleFunc("/probe", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		msg, _ := json.Marshal(Notification{JSONRPC: "2.0", Method: NotifyRecordedEvent, Params: json.RawMessage(`{"action":"tap"}`)})
		deadline := time.Now().Add(time.Duration(n) * time.Millisecond)
		for time.Now().Before(deadline) {
			if c.WriteMessage(websocket.TextMessage, msg) != nil {
				return
			}
		}
		for {
			if _, _, err := c.ReadMessage(); err != nil {
				return
			}
		}
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: mux}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	_, p, _ := net.SplitHostPort(ln.Addr().String())
	port, _ = strconv.Atoi(p)
	return port
}

// The handler is taken off (by a recording that ends) while notifications are arriving: that must not be a data race (run with -race), and a
// handler that was set is called for the notifications that came while it was on.
func TestTheNotificationHandlerCanBeChangedWhileNotificationsArrive(t *testing.T) {
	port := notifyServer(t, 1500)
	c, err := DialWithOptions(context.Background(), DialOptions{Host: "127.0.0.1", Port: port, DialTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	var called atomic.Int64
	handler := func(string, json.RawMessage) { called.Add(1) }
	c.SetOnNotify(handler)
	deadline := time.Now().Add(5 * time.Second)
	for called.Load() == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if called.Load() == 0 {
		t.Fatal("no notification reached the handler")
	}
	// notifications are arriving now: take the handler off and put it back, over and over
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		end := time.Now().Add(700 * time.Millisecond)
		for time.Now().Before(end) {
			c.SetOnNotify(nil)
			c.SetOnNotify(handler)
		}
	}()
	wg.Wait()
	if c.NotifyHandler() == nil {
		t.Error("the handler that was set last is not there")
	}
}

func TestNotifyHandlerIsWhatSetOnNotifySet(t *testing.T) {
	port := notifyServer(t, 0)
	c, err := DialWithOptions(context.Background(), DialOptions{Host: "127.0.0.1", Port: port, DialTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	if c.NotifyHandler() != nil {
		t.Fatal("a new client has a handler")
	}
	c.SetOnNotify(func(string, json.RawMessage) {})
	if c.NotifyHandler() == nil {
		t.Error("SetOnNotify did not set it")
	}
	c.SetOnNotify(nil)
	if c.NotifyHandler() != nil {
		t.Error("SetOnNotify(nil) did not take it off")
	}
}
