package probelink

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

// doneServer is a WebSocket agent that holds each connection open until it is told to drop it.
func doneServer(t *testing.T) (port int, drop func()) {
	t.Helper()
	up := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	conns := make(chan *websocket.Conn, 4)
	mux := http.NewServeMux()
	mux.HandleFunc("/probe", func(w http.ResponseWriter, r *http.Request) {
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		conns <- c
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
	return port, func() { (<-conns).Close() }
}

func dialDone(t *testing.T, port int) *Client {
	t.Helper()
	c, err := DialWithOptions(context.Background(), DialOptions{Host: "127.0.0.1", Port: port, DialTimeout: 5 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func isDone(c *Client, within time.Duration) bool {
	select {
	case <-c.Done():
		return true
	case <-time.After(within):
		return false
	}
}

// Done is how a caller learns that the app's connection is gone without asking again and again.
func TestDoneIsClosedWhenTheAgentDropsTheConnection(t *testing.T) {
	port, drop := doneServer(t)
	c := dialDone(t, port)
	if isDone(c, 100*time.Millisecond) {
		t.Fatal("Done is closed while the connection is up")
	}
	if !c.Connected() {
		t.Fatal("not connected")
	}
	drop()
	if !isDone(c, 5*time.Second) {
		t.Fatal("Done was not closed when the agent dropped the connection")
	}
	if c.Connected() {
		t.Error("Connected is still true after the connection dropped")
	}
}

func TestDoneIsClosedByClose(t *testing.T) {
	port, _ := doneServer(t)
	c := dialDone(t, port)
	_ = c.Close()
	if !isDone(c, time.Second) {
		t.Fatal("Done was not closed by Close")
	}
}

// A connection that drops and is then closed (the usual order: the loss is seen, then the owner cleans up) closes Done once: closing it twice would panic.
func TestDoneSurvivesADropFollowedByClose(t *testing.T) {
	port, drop := doneServer(t)
	c := dialDone(t, port)
	drop()
	if !isDone(c, 5*time.Second) {
		t.Fatal("Done was not closed by the drop")
	}
	_ = c.Close()
	_ = c.Close()
}
