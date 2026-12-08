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

// A handler may call the client (a recording that ends takes its own handler off, and asks Connected): the read loop must not hold the client's lock
// while it calls the handler, or that call waits for a lock its own goroutine holds.
func TestAHandlerCanCallTheClientWhileItRuns(t *testing.T) {
	port := notifyServer(t, 300)
	c, err := DialWithOptions(context.Background(), DialOptions{Host: "127.0.0.1", Port: port, DialTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// With a read loop stuck inside the client's lock, Close would wait for it too: do not let the test hang on its own cleanup.
		closed := make(chan struct{})
		go func() { _ = c.Close(); close(closed) }()
		select {
		case <-closed:
		case <-time.After(time.Second):
		}
	})
	answered := make(chan bool, 1)
	c.SetOnNotify(func(string, json.RawMessage) {
		connected := c.Connected() // takes the client's lock
		c.SetOnNotify(nil)         // and again, as a recording that ends does
		select {
		case answered <- connected:
		default:
		}
	})
	select {
	case connected := <-answered:
		if !connected {
			t.Error("Connected said the client was closed from inside the handler")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("a handler that calls the client did not return: the read loop holds the client's lock while it calls the handler")
	}
	if c.NotifyHandler() != nil {
		t.Error("the handler took itself off and is still set")
	}
}
