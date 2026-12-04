package probelink

import (
	"context"
	"encoding/json"
	"time"
)

// ProbeClient is the interface for communicating with the ProbeAgent.
// Both the WebSocket Client and the HTTP HTTPClient implement this interface.
type ProbeClient interface {
	Call(ctx context.Context, method string, params any) (json.RawMessage, error)
	Ping(ctx context.Context) error
	// Handshake performs the initial connect-time version exchange: sends
	// clientVersion to the agent and returns whatever version the agent
	// reports (AgentVersion is "" if the agent predates this field). It does
	// not compare versions itself — see VersionMismatchWarning and
	// MajorVersionIncompatible for that.
	Handshake(ctx context.Context, clientVersion string) (*HandshakeResult, error)
	Close() error
	Connected() bool
	WaitSettled(ctx context.Context, timeout time.Duration) error

	// High-level commands
	Open(ctx context.Context, screen string) error
	Tap(ctx context.Context, sel SelectorParam) error
	TypeText(ctx context.Context, sel SelectorParam, text string) error
	See(ctx context.Context, params SeeParams) error
	Wait(ctx context.Context, params WaitParams) error
	Swipe(ctx context.Context, direction string, sel *SelectorParam, startPercent, percent int) error
	Scroll(ctx context.Context, direction string, sel *SelectorParam) error
	LongPress(ctx context.Context, sel SelectorParam) error
	DoubleTap(ctx context.Context, sel SelectorParam) error
	PointerAt(ctx context.Context, p PointerParams) error            // FP-169: tap, double tap, long press or swipe at a point
	ReadText(ctx context.Context, sel SelectorParam) (string, error) // FP-170: the text a widget shows
	Clear(ctx context.Context, sel SelectorParam) error
	Screenshot(ctx context.Context, name string) (string, error)
	DumpWidgetTree(ctx context.Context) (string, error)
	SelectorBounds(ctx context.Context, sel SelectorParam) (BoundsResult, error)
	RunDart(ctx context.Context, code string) error
	RegisterMock(ctx context.Context, m MockParam) error
	HTTPLog(ctx context.Context, p HTTPLogParams) (HTTPLogResult, error)
	HTTPClear(ctx context.Context, mocks bool) error
	PerfStart(ctx context.Context) error
	PerfSnapshot(ctx context.Context) (PerfSnapshot, error)
	PerfStop(ctx context.Context) (PerfSnapshot, error)
	DeviceAction(ctx context.Context, action, value string) error
	SaveLogs(ctx context.Context) error
	CopyToClipboard(ctx context.Context, text string) error
	PasteFromClipboard(ctx context.Context) (string, error)
	VerifyBrowser(ctx context.Context) error
	SetNextToken(ctx context.Context, token string) error
	OpenLink(ctx context.Context, url string) error
	SetTimeDilation(ctx context.Context, factor float64) error
	DrainOutput(ctx context.Context) (map[string]string, error)
}

// PerfBudgetStarter is implemented by clients that can open a measuring window with a slow-frame
// budget (agent 0.25 and later honour it; older agents ignore it). The CLI falls back to PerfStart.
type PerfBudgetStarter interface {
	PerfStartBudget(ctx context.Context, budgetMs float64) error
}
