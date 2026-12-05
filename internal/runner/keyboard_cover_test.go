package runner

import (
	"context"
	"testing"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// keyboardClient records the selector each pointer or typing action sends to the agent.
type keyboardClient struct {
	*scriptedClient
	sent map[string]probelink.SelectorParam
}

func (k *keyboardClient) Tap(ctx context.Context, sel probelink.SelectorParam) error {
	k.sent["tap"] = sel
	return nil
}

func (k *keyboardClient) LongPress(ctx context.Context, sel probelink.SelectorParam) error {
	k.sent["long press"] = sel
	return nil
}

func (k *keyboardClient) DoubleTap(ctx context.Context, sel probelink.SelectorParam) error {
	k.sent["double tap"] = sel
	return nil
}

func (k *keyboardClient) TypeText(ctx context.Context, sel probelink.SelectorParam, text string) error {
	k.sent["type into"] = sel
	return nil
}

func (k *keyboardClient) See(ctx context.Context, p probelink.SeeParams) error {
	k.sent["see"] = p.Selector
	return nil
}

// FP-277: the run's setting reaches the agent on the selector of tap, long press, double tap and type into, and only on those: the agent closes the
// keyboard first when the target is under it, and fails the step when the setting is off. An assertion never carries it.
func TestCloseKeyboardBeforeActionReachesTheAgent(t *testing.T) {
	steps := `  tap "Sign in"
  long press "Sign in"
  double tap "Sign in"
  type "me@example.com" into "Email"
  see "Sign in"
`
	for _, on := range []bool{false, true} {
		name := "off"
		if on {
			name = "on"
		}
		t.Run(name, func(t *testing.T) {
			SetCloseKeyboardBeforeAction(on)
			t.Cleanup(func() { SetCloseKeyboardBeforeAction(false) })
			prog, err := parser.ParseFile("test \"t\"\n" + steps)
			if err != nil {
				t.Fatal(err)
			}
			kc := &keyboardClient{
				scriptedClient: &scriptedClient{fakeAIClient: &fakeAIClient{}, tapAlwaysOK: true, seeAlwaysOK: true},
				sent:           map[string]probelink.SelectorParam{},
			}
			e := NewExecutor(kc, nil, nil, 5*time.Second, false)
			for _, st := range prog.Tests[0].Body {
				if err := e.dispatchStep(context.Background(), context.Background(), st); err != nil {
					t.Fatal(err)
				}
			}
			for _, verb := range []string{"tap", "long press", "double tap", "type into"} {
				sel, ok := kc.sent[verb]
				if !ok {
					t.Fatalf("%s: nothing reached the agent", verb)
				}
				if sel.CloseKeyboard != on {
					t.Errorf("%s: close_keyboard = %v; want %v", verb, sel.CloseKeyboard, on)
				}
			}
			if kc.sent["see"].CloseKeyboard {
				t.Error("see: an assertion must not carry close_keyboard")
			}
		})
	}
}
