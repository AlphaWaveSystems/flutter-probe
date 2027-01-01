package probelink

import (
	"encoding/json"
	"fmt"
	"sync/atomic"
)

// JSON-RPC 2.0 message types used by ProbeLink.

var idCounter uint64

func nextID() uint64 {
	return atomic.AddUint64(&idCounter, 1)
}

// Request is a JSON-RPC 2.0 request.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Response is a JSON-RPC 2.0 response.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      uint64          `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *RPCError       `json:"error,omitempty"`
}

// RPCError is a JSON-RPC 2.0 error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *RPCError) Error() string {
	return fmt.Sprintf("rpc error %d: %s", e.Code, e.Message)
}

// Notification is a JSON-RPC 2.0 notification (no ID).
type Notification struct {
	JSONRPC string          `json:"jsonrpc"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// NewRequest creates a new JSON-RPC request with an auto-incremented ID.
func NewRequest(method string, params any) (*Request, error) {
	raw, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return &Request{
		JSONRPC: "2.0",
		ID:      nextID(),
		Method:  method,
		Params:  raw,
	}, nil
}

// ---- Command parameter types ----

// TapParams targets a widget by selector.
type TapParams struct {
	Selector SelectorParam `json:"selector"`
	// Smooth holds a tap's press long enough to be seen (probe test --smooth). Only `tap` sends it.
	Smooth bool `json:"smooth,omitempty"`
}

// SelectorBoundsParams requests a widget's on-screen bounding box.
type SelectorBoundsParams struct {
	Selector SelectorParam `json:"selector"`
	// All asks for the count and the box of every match (probe_agent 0.35.0 and later). A caller that does not send it is answered with the first
	// box when the selector matches one widget, and with an error when it matches several: the CLI before 0.35.0 covers the first box only and
	// ignores every other field, so it must not be given the first box of several (FP-314). The CLI from 0.35.0 always sends it, for every use of
	// the call, and reads the first match from X, Y, Width and Height as before. An older agent ignores the field.
	All bool `json:"all,omitempty"`
}

// TypeParams enters text into a widget.
type TypeParams struct {
	Selector SelectorParam `json:"selector"`
	Text     string        `json:"text"`
	// Smooth enters the text a few characters at a time.
	Smooth bool `json:"smooth,omitempty"`
}

// SeeParams checks widget visibility.
type SeeParams struct {
	Selector SelectorParam `json:"selector"`
	Negated  bool          `json:"negated"`
	Count    int           `json:"count,omitempty"`
	Check    string        `json:"check,omitempty"`
	CheckVal string        `json:"check_val,omitempty"`
	Pattern  string        `json:"pattern,omitempty"`
}

// WaitParams controls wait behaviour.
type WaitParams struct {
	Kind     string  `json:"kind"` // appears | disappears | page_load | network_idle | duration
	Target   string  `json:"target,omitempty"`
	Duration float64 `json:"duration,omitempty"` // seconds
	Timeout  float64 `json:"timeout,omitempty"`
	Pattern  string  `json:"pattern,omitempty"` // appears: the text must also match this regular expression
	Loose    bool    `json:"loose,omitempty"`   // fold case, accents, apostrophes and whitespace when matching text
}

// SwipeParams controls a swipe gesture.
type SwipeParams struct {
	Direction string         `json:"direction"` // up | down | left | right
	Selector  *SelectorParam `json:"selector,omitempty"`
	Percent   int            `json:"percent,omitempty"` // how far to travel, percent of the element or screen; 0 = the agent's default (50)
	// StartPercent is where the swipe starts, counted from the edge it starts at; 0 = the centre. Sent only for a swipe on a
	// target with a start, and an agent without CapabilitySwipeFrom never receives it (the client refuses first).
	StartPercent int `json:"start_percent,omitempty"`
}

// ScrollParams controls a scroll action.
type ScrollParams struct {
	Direction string         `json:"direction"`
	Selector  *SelectorParam `json:"selector,omitempty"`
	// Until, when set, makes the agent keep scrolling until this target is on
	// screen (FP-13). Agents that predate it ignore the field and scroll once.
	Until *SelectorParam `json:"until,omitempty"`
	// Smooth animates the scroll instead of jumping.
	Smooth bool `json:"smooth,omitempty"`
}

// OpenParams opens the app or a named screen.
type OpenParams struct {
	Screen string `json:"screen,omitempty"` // empty = launch app
}

// SelectorParam describes a widget locator.
type SelectorParam struct {
	Kind          string    `json:"kind"` // text | id | type | ordinal | positional | relational | containing
	Text          string    `json:"text,omitempty"`
	Ordinal       int       `json:"ordinal,omitempty"`
	Container     string    `json:"container,omitempty"`
	Relation      string    `json:"relation,omitempty"`       // below | above | left_of | right_of
	Anchor        string    `json:"anchor,omitempty"`         // anchor element text for relational selectors; the text a "containing" selector's widget must hold
	TextIsID      bool      `json:"text_is_id,omitempty"`     // text is an id, not visible text (positional, relational and containing selectors)
	RefIsID       bool      `json:"ref_is_id,omitempty"`      // container or anchor is an id, not visible text
	Loose         bool      `json:"loose,omitempty"`          // fold case, accents, apostrophes and whitespace when matching text
	Match         string    `json:"match,omitempty"`          // how Text is compared: "" a substring (default), "exact" the whole text, "regex" a regular expression that matches the whole text (FP-258)
	CloseKeyboard bool      `json:"close_keyboard,omitempty"` // tap, long press, double tap and type into only: close the on-screen keyboard first when the target is under it, instead of failing the step (FP-277)
	Chain         ScopeRefs `json:"chain,omitempty"`          // positional: the outer containers beyond Container, nearest first; Container must itself be inside the first, that inside the next (FP-241)
	Also          ScopeRefs `json:"also,omitempty"`           // containing: the further operands the widget's subtree must also hold, besides Anchor (FP-241)
	State         string    `json:"state_filter,omitempty"`   // a state the matched widget must be in: enabled | disabled | checked | focused | selected | filled | empty; the others are left out (FP-259)
}

// ScopeRefs is a list of extra operands of a scoped selector kept as its JSON text, `[{"text":"Row"},{"text":"list","is_id":true}]` (a visible text, or an id
// when is_id is set), empty for none. A string keeps SelectorParam comparable with ==, as it was before FP-241, and is written to the wire as the array itself.
type ScopeRefs string

// MarshalJSON writes the list as a JSON array.
func (r ScopeRefs) MarshalJSON() ([]byte, error) {
	if r == "" {
		return []byte("null"), nil
	}
	return []byte(r), nil
}

// UnmarshalJSON keeps the JSON array as text.
func (r *ScopeRefs) UnmarshalJSON(b []byte) error {
	if string(b) == "null" {
		*r = ""
		return nil
	}
	*r = ScopeRefs(b)
	return nil
}

// ScreenshotResult is returned by the take_screenshot command.
type ScreenshotResult struct {
	Path string `json:"path"`           // absolute path on device
	Data string `json:"data,omitempty"` // base64-encoded PNG data (for cloud mode)
	// KeyboardInset is the height, in logical pixels, of the on-screen keyboard the view reports (its bottom view inset) when the capture was
	// made; 0 or absent when no keyboard is up, or from an agent that predates the field (FP-278). The agent's capture is the Flutter surface
	// only, so a keyboard that is up is not in the picture.
	KeyboardInset float64 `json:"keyboardInset,omitempty"`
	// LogicalWidth and LogicalHeight are the size of the Flutter view in logical pixels, the unit a widget's bounds (probe.selector_bounds) are in:
	// the picture's pixel size over them is the scale between the two (FP-307). Agents before 0.26.0 do not send them.
	LogicalWidth  float64 `json:"logicalWidth,omitempty"`
	LogicalHeight float64 `json:"logicalHeight,omitempty"`
}

// MockParam registers an HTTP mock.
type MockParam struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Status  int               `json:"status"`
	Body    string            `json:"body,omitempty"`
	Headers map[string]string `json:"headers,omitempty"`
	DelayMs int               `json:"delay_ms,omitempty"`
	Fail    bool              `json:"fail,omitempty"` // drop the connection instead of answering
}

// PerfSnapshot is what the agent measured inside the app during a measuring window.
type PerfSnapshot struct {
	DurationMs    int     `json:"durationMs"`
	Frames        int     `json:"frames"`
	SlowFrames    int     `json:"slowFrames"`
	SlowFramePct  float64 `json:"slowFramePct"`
	FrameP50Ms    float64 `json:"frameP50Ms"`
	FrameP95Ms    float64 `json:"frameP95Ms"`
	FrameP99Ms    float64 `json:"frameP99Ms"`
	FrameMaxMs    float64 `json:"frameMaxMs"`
	BuildAvgMs    float64 `json:"buildAvgMs"`
	RasterAvgMs   float64 `json:"rasterAvgMs"`
	RSSStartBytes int64   `json:"rssStartBytes"`
	RSSPeakBytes  int64   `json:"rssPeakBytes"`
	RSSEndBytes   int64   `json:"rssEndBytes"`
	Measuring     bool    `json:"measuring"`
	FrameBudgetMs float64 `json:"frameBudgetMs,omitempty"` // the slow-frame budget the window used (absent on agents before 0.25)
}

// HTTPLogParams selects recorded HTTP exchanges (probe.http_log).
type HTTPLogParams struct {
	Method    string `json:"method,omitempty"`
	Pattern   string `json:"pattern,omitempty"` // path with * wildcards, or a full URL
	Since     int    `json:"since,omitempty"`   // only exchanges with seq > Since
	Last      bool   `json:"last,omitempty"`    // only the newest match
	CountOnly bool   `json:"count_only,omitempty"`
	NoBodies  bool   `json:"no_bodies,omitempty"` // omit request/response bodies (for summaries)
}

// HTTPEntry is one recorded request/response pair.
type HTTPEntry struct {
	Seq             int               `json:"seq"`
	Method          string            `json:"method"`
	URL             string            `json:"url"`
	Status          int               `json:"status"`
	DurationMs      int               `json:"durationMs"`
	Mocked          bool              `json:"mocked"`
	Error           string            `json:"error,omitempty"`
	RequestHeaders  map[string]string `json:"requestHeaders"`
	ResponseHeaders map[string]string `json:"responseHeaders"`
	RequestBody     string            `json:"requestBody"`
	ResponseBody    string            `json:"responseBody"`
	RequestBytes    int64             `json:"requestBytes"`
	ResponseBytes   int64             `json:"responseBytes"`
}

// HTTPLogResult is the answer of probe.http_log.
type HTTPLogResult struct {
	Epoch   string      `json:"epoch"` // changes when the app process restarts (seq starts over)
	Latest  int         `json:"latest"`
	Count   int         `json:"count"` // matches, before Last / CountOnly
	Entries []HTTPEntry `json:"entries"`
}

// DartParam runs Dart code on the agent.
type DartParam struct {
	Code string `json:"code"`
}

// GenericResult is used when the response is a simple OK/error.
type GenericResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

// PingParams carries the CLI's version so the agent can log it and, in the
// future, adjust behaviour for known-incompatible CLI versions. ClientVersion
// is empty for `dev` builds without ldflags-injected version info — the
// agent must treat that as "unknown," not as evidence of incompatibility.
// Older agents that don't read this field simply ignore it (JSON-RPC params
// are decoded leniently), so this is safe to send unconditionally.
type PingParams struct {
	ClientVersion string `json:"client_version,omitempty"`
}

// PingResult extends the plain {"ok":true} shape with the agent's own
// version. AgentVersion is empty when talking to an agent built before this
// field existed — that must be treated as "unknown," never as a mismatch.
type PingResult struct {
	OK           bool     `json:"ok"`
	AgentVersion string   `json:"agent_version,omitempty"`
	Capabilities []string `json:"capabilities,omitempty"`
	// The app's own build, as its Flutter tool recorded it (see HandshakeResult). Optional: an older agent sends none of them.
	FlutterVersion    OptionalText `json:"flutter_version,omitempty"`
	FlutterChannel    OptionalText `json:"flutter_channel,omitempty"`
	FrameworkRevision OptionalText `json:"framework_revision,omitempty"`
	DartVersion       OptionalText `json:"dart_version,omitempty"`
	// AppID is the application id of the app the agent runs in (see HandshakeResult). Optional: an older agent sends none.
	AppID OptionalText `json:"app_id,omitempty"`
	// ViewReadyMS is how long the agent waited for the app's view to get its real size before it answered (see HandshakeResult). Optional: an
	// older agent sends none. Kept raw: only a plain integer in range is read (viewReadyMS).
	ViewReadyMS json.RawMessage `json:"view_ready_ms,omitempty"`
}

// OptionalText is a text field an app may send or not. Anything but a JSON string (a number, null, an object) reads as "": an app is not trusted to send the
// right type, and a field it gets wrong must not fail the connect.
type OptionalText string

// UnmarshalJSON implements json.Unmarshaler.
func (t *OptionalText) UnmarshalJSON(b []byte) error {
	var s string
	if err := json.Unmarshal(b, &s); err != nil {
		*t = ""
		return nil
	}
	*t = OptionalText(s)
	return nil
}

// WidgetTreeResult contains the serialised widget tree.
type WidgetTreeResult struct {
	Tree string `json:"tree"`
}

// CodeConnectionClosed is the client-side error code for pending calls that
// were failed because the connection dropped. It is deliberately not -32000:
// the agent uses -32000 for ordinary step timeouts ("Timed out waiting for X"),
// and the two used to be indistinguishable — so a failed `wait` was treated as
// a dead connection and burned the whole auto-reconnect budget (FP-13).
const CodeConnectionClosed = -32099

// VisibleSummaryResult is a short snapshot of the visible text strings and
// string-valued ValueKeys on screen (FP-13), for failure diagnostics.
type VisibleSummaryResult struct {
	Texts []string `json:"texts"`
	Keys  []string `json:"keys"`
	// Detail is what a newer agent adds so that a reader can tell whether the snapshot is complete. It is nil when the agent did not send all of it in the
	// right shape (an older agent, or a malformed answer): a reader must then treat the snapshot as incomplete, not as empty.
	Detail *VisibleDetail `json:"-"`
}

// VisibleDetail is the part of the visible_summary answer that says what the snapshot leaves out.
type VisibleDetail struct {
	EditableTexts []string // the text of every visible field that is not obscured, whether or not a Text holds the same text
	RichTexts     []string // the texts of visible RichTexts that no Text and no Icon built
	Max           int      // the cap of each list
	Truncated     bool     // true when any list saw more than Max
	Counts        map[string]int
}

// UnmarshalJSON reads texts and keys as before (a wrong type there is an error, as it always was) and the newer keys leniently: every one of editable_texts,
// rich_texts, max and truncated must be present with its own type for Detail to be set; any other case leaves it nil. A key an app could not have made (the
// agent builds all of them) is not trusted to be well formed.
func (r *VisibleSummaryResult) UnmarshalJSON(b []byte) error {
	var base struct {
		Texts []string `json:"texts"`
		Keys  []string `json:"keys"`
	}
	if err := json.Unmarshal(b, &base); err != nil {
		return err
	}
	r.Texts, r.Keys, r.Detail = base.Texts, base.Keys, nil
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	var d VisibleDetail
	if json.Unmarshal(raw["editable_texts"], &d.EditableTexts) != nil || raw["editable_texts"] == nil || d.EditableTexts == nil {
		return nil
	}
	if json.Unmarshal(raw["rich_texts"], &d.RichTexts) != nil || raw["rich_texts"] == nil || d.RichTexts == nil {
		return nil
	}
	var max float64
	if json.Unmarshal(raw["max"], &max) != nil || raw["max"] == nil || max < 1 || max != float64(int(max)) {
		return nil
	}
	d.Max = int(max)
	if json.Unmarshal(raw["truncated"], &d.Truncated) != nil || raw["truncated"] == nil || string(raw["truncated"]) != "true" && string(raw["truncated"]) != "false" {
		return nil
	}
	if raw["counts"] != nil {
		_ = json.Unmarshal(raw["counts"], &d.Counts) // optional: used only to check that no list saw more than it reported
	}
	r.Detail = &d
	return nil
}

// CodeWidgetNotFound is the error code of the agent for a selector that matches nothing.
const CodeWidgetNotFound = -32001

// The other codes of the agent's errors that a caller tells apart (the agent's ProbeError, probe_agent/lib/src/protocol.dart).
const (
	CodeTimeout       = -32000 // the agent waited for something and gave up
	CodeAssertFailed  = -32002 // the step ran and what it checked was not so
	CodeInvalidParams = -32602 // the call was malformed
	CodeInternalError = -32603 // the agent could not do it
)

// BoundsResult is a widget's on-screen pixel bounding box (top-left origin).
// Used to redact a widget's region from a screenshot before it's sent to an
// AI provider for a "with ai" assertion.
type BoundsResult struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
	// Count is how many widgets the selector matches, and Matches the box of each of them (up to a cap), sent by probe_agent 0.35.0 and later. X, Y,
	// Width and Height are the first match, as they always were. An agent that does not send them leaves both unset: the host then does not know
	// whether there is more than one match (FP-314).
	Count   int         `json:"count,omitempty"`
	Matches []BoundsBox `json:"matches,omitempty"`
}

// BoundsBox is one widget's box in logical pixels.
type BoundsBox struct {
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

// UnmarshalJSON reads a box only when all four numbers are there. A box with a missing field would decode to zeros, and a zero size is a widget that has
// nothing on screen: a malformed answer must fail the redaction, never read as a widget with nothing to hide (FP-314).
func (b *BoundsBox) UnmarshalJSON(data []byte) error {
	var f map[string]*float64
	if err := json.Unmarshal(data, &f); err != nil {
		return err
	}
	for _, k := range []string{"x", "y", "width", "height"} {
		if f[k] == nil {
			return fmt.Errorf("a match box of the agent's answer has no %q", k)
		}
	}
	b.X, b.Y, b.Width, b.Height = *f["x"], *f["y"], *f["width"], *f["height"]
	return nil
}

// DeviceActionParams handles device-level actions.
type DeviceActionParams struct {
	Action string `json:"action"` // rotate_landscape | rotate_portrait | toggle_dark_mode | set_locale | ...
	Value  string `json:"value,omitempty"`
}

// ---- Method names ----

const (
	MethodOpen           = "probe.open"
	MethodTap            = "probe.tap"
	MethodType           = "probe.type"
	MethodSee            = "probe.see"
	MethodWait           = "probe.wait"
	MethodSwipe          = "probe.swipe"
	MethodScroll         = "probe.scroll"
	MethodLongPress      = "probe.long_press"
	MethodDoubleTap      = "probe.double_tap"
	MethodClear          = "probe.clear"
	MethodClose          = "probe.close"
	MethodDrag           = "probe.drag"
	MethodScreenshot     = "probe.screenshot"
	MethodDumpTree       = "probe.dump_tree"
	MethodVisibleSummary = "probe.visible_summary"
	MethodSelectorBounds = "probe.selector_bounds"
	MethodWebView        = "probe.webview" // the page of a webview_flutter WebView, through three fixed templates of the agent (capability webview_js)
	MethodRunDart        = "probe.run_dart"
	MethodMock           = "probe.mock"
	MethodHTTPLog        = "probe.http_log"
	MethodHTTPClear      = "probe.http_clear"
	MethodPerfStart      = "probe.perf_start"
	MethodPerfSnapshot   = "probe.perf_snapshot"
	MethodPerfStop       = "probe.perf_stop"
	MethodDeviceAction   = "probe.device_action"
	MethodPing           = "probe.ping"
	MethodSettled        = "probe.settled" // wait for triple-signal sync
	MethodSaveLogs       = "probe.save_logs"
	MethodStartRecording = "probe.start_recording"
	MethodStopRecording  = "probe.stop_recording"

	// Clipboard and browser verification (v0.4.0)
	MethodCopyClipboard  = "probe.copy_clipboard"
	MethodPasteClipboard = "probe.paste_clipboard"
	MethodVerifyBrowser  = "probe.verify_browser"

	// Token management
	MethodSetNextToken = "probe.set_next_token"

	// Launch arguments (FP-262): the CLI tells the agent which arguments it launched the app with
	MethodSetLaunchArgs = "probe.set_launch_args"

	// New commands (v0.5.7)
	MethodOpenLink        = "probe.open_link"
	MethodSetTimeDilation = "probe.set_time_dilation"
	MethodSetOutput       = "probe.set_output"
	MethodDrainOutput     = "probe.drain_output"

	// Biometric simulation signal (v0.9.8)
	// Sent by CLI after firing platform biometric commands so the agent-side
	// Dart Completer resolves without depending on LAContext behaviour.
	MethodBiometricSignal = "probe.biometric_signal"

	// Native-prompt signal API (v0.9.9)
	// Sent by `deliver signal "name" ["value"]` — resolves a pending
	// awaitSignal(name) call in the Flutter app.
	MethodSignal = "probe.signal"

	// Notification methods (agent → CLI, no response expected)
	NotifyRecordedEvent = "probe.recorded_event"
	NotifyExecDart      = "probe.exec_dart"
	NotifyRestartApp    = "probe.restart_app"
)
