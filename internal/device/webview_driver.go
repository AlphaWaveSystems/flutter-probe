package device

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// lookupValue is what the page's lookup function (findFunction) answered. It is the page's word and is checked by callFindFunction before it is used.
type lookupValue struct {
	Invalid  bool    `json:"invalid"`
	Count    int     `json:"count"`
	Visible  bool    `json:"visible"`
	Focused  bool    `json:"focused"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
	VW       float64 `json:"vw"`
	VH       float64 `json:"vh"`
	Text     string  `json:"text"`
	TextLen  int     `json:"textLength"`
	Tag      string  `json:"tag"`
	Type     string  `json:"inputType"`
	ReadOnly bool    `json:"readOnly"`
	Disabled bool    `json:"disabled"`
	Editable bool    `json:"editable"`
}

// pageDriver is how a WebViewSession reaches one page: the three things a step needs from it. The Android driver speaks the Chrome DevTools Protocol over an adb
// forward (cdpDriver); the iOS driver asks the app's own agent (agentDriver). The session on top (find, tap, type, see, wait, read) is the same for both: the
// checks of what the page says, the messages, the masking. An error a driver returns is the error the step reports, with the page's text already masked.
type pageDriver interface {
	// lookup runs findFunction with the selector and the mode ("find", "focus" or "read") and answers what the page answered. maxText is the longest text to fetch.
	lookup(ctx context.Context, sel Selector, mode string, maxText int) (lookupValue, error)
	// click presses and releases at a point of the page's viewport, in CSS pixels.
	click(ctx context.Context, x, y float64) error
	// insert types text at the caret of the element that holds the focus. The text is never put in an error.
	insert(ctx context.Context, text string) error
	// close ends the connection to the page.
	close() error
}

// cdpDriver reaches the page of an Android WebView through its DevTools connection.
type cdpDriver struct {
	conn   *CDPConn
	redact func(string) string
}

func (d *cdpDriver) close() error { return d.conn.Close() }

func (d *cdpDriver) lookup(ctx context.Context, sel Selector, mode string, maxText int) (lookupValue, error) {
	win, err := d.conn.Call(ctx, "Runtime.evaluate", map[string]any{"expression": "window", "returnByValue": false})
	if err != nil {
		return lookupValue{}, d.callError(ctx, err)
	}
	var w struct {
		Result struct {
			ObjectID string `json:"objectId"`
		} `json:"result"`
	}
	if json.Unmarshal(win, &w) != nil || w.Result.ObjectID == "" {
		return lookupValue{}, &WebViewError{Kind: "page error", Message: "the WebView page did not give a window object"}
	}
	res, err := d.conn.Call(ctx, "Runtime.callFunctionOn", map[string]any{
		"objectId":            w.Result.ObjectID,
		"functionDeclaration": findFunction,
		"arguments":           []map[string]any{{"value": string(sel.Kind)}, {"value": sel.Value}, {"value": maxText}, {"value": mode}},
		"returnByValue":       true,
		"awaitPromise":        false,
	})
	if err != nil {
		return lookupValue{}, d.callError(ctx, err)
	}
	var out struct {
		Result struct {
			Value lookupValue `json:"value"`
		} `json:"result"`
		ExceptionDetails json.RawMessage `json:"exceptionDetails"`
	}
	if json.Unmarshal(res, &out) != nil || len(out.ExceptionDetails) > 0 {
		// the exception text can quote the page; it is not repeated
		return lookupValue{}, &WebViewError{Kind: "page error", Message: "the WebView page could not run the lookup"}
	}
	return out.Result.Value, nil
}

func (d *cdpDriver) click(ctx context.Context, x, y float64) error {
	for _, typ := range []string{"mousePressed", "mouseReleased"} {
		if _, err := d.conn.Call(ctx, "Input.dispatchMouseEvent", map[string]any{"type": typ, "x": x, "y": y, "button": "left", "clickCount": 1}); err != nil {
			return d.callError(ctx, err)
		}
	}
	return nil
}

func (d *cdpDriver) insert(ctx context.Context, text string) error {
	if _, err := d.conn.Call(ctx, "Input.insertText", map[string]any{"text": text}); err != nil {
		return d.insertError(ctx, err)
	}
	return nil
}

// insertError turns a failed Input.insertText into the error of the step. A DevTools error carries no word of the page's message: the message can quote the typed text
// in another case, percent-encoded, normalised differently or with a line break (the DevTools client has already turned control characters into spaces by the time
// the error exists), and no replacement of the text in a message can be complete. The step says only that the page refused the text and the code of the error. Every
// other failure (a cancelled step, a malformed reply, a lost connection) has a fixed message in callError.
func (d *cdpDriver) insertError(ctx context.Context, err error) error {
	var ce *CDPError
	if ctx.Err() == nil && errors.As(err, &ce) {
		return &WebViewError{Kind: "page error", Message: fmt.Sprintf("the WebView page refused to insert the <typed text> (a DevTools error, code %d); its message is not shown, because it could quote the text", ce.Code)}
	}
	return d.callError(ctx, err)
}

// callError turns a failed Call into the error a step reports: the context's own error, or a lost connection.
func (d *cdpDriver) callError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, ErrMalformedReply) {
		return &WebViewError{Kind: "page error", Message: ErrMalformedReply.Error()}
	}
	var ce *CDPError
	if errors.As(err, &ce) {
		return &WebViewError{Kind: "page error", Message: "the WebView page refused the command: " + maskedShown(d.redact, ce.Message)}
	}
	return &WebViewError{Kind: "connection lost", Message: "the WebView page changed or closed while the step ran"}
}
