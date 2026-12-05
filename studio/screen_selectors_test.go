package main

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

type summaryFakeClient struct {
	probelink.ProbeClient
	res probelink.VisibleSummaryResult
	err error
}

func (f *summaryFakeClient) VisibleSummary(context.Context) (probelink.VisibleSummaryResult, error) {
	return f.res, f.err
}

func TestScreenSelectorsFrom(t *testing.T) {
	long := strings.Repeat("x", maxSelectorRunes+1)
	tests := []struct {
		name        string
		res         probelink.VisibleSummaryResult
		texts, keys []string
		partial     bool
	}{
		{
			name:    "an old agent: items kept once, the snapshot is partial",
			res:     probelink.VisibleSummaryResult{Texts: []string{"Login", "Login", "Sign up"}, Keys: []string{"email_field", "email_field"}},
			texts:   []string{"Login", "Sign up"},
			keys:    []string{"email_field"},
			partial: true,
		},
		{
			name: "a complete answer adds the fields and rich texts",
			res: probelink.VisibleSummaryResult{
				Texts: []string{"Welcome"}, Keys: []string{"counter_button", "key2"},
				Detail: &probelink.VisibleDetail{EditableTexts: []string{"alice@example.test"}, RichTexts: []string{"Terms"}, Max: 50},
			},
			texts: []string{"Welcome", "alice@example.test", "Terms"},
			keys:  []string{"counter_button", "key2"},
		},
		{
			name: "unusable items are left out and the list says it is partial",
			res: probelink.VisibleSummaryResult{
				Texts:  []string{"", "two\nlines", "tab\there", long, "ok"},
				Keys:   []string{"has space", "9starts_with_digit", "a-b", "valid_1", `q"uote`},
				Detail: &probelink.VisibleDetail{Max: 50},
			},
			texts:   []string{"ok"},
			keys:    []string{"valid_1"},
			partial: true,
		},
		{
			name:  "the agent says it capped a list",
			res:   probelink.VisibleSummaryResult{Texts: []string{"a"}, Detail: &probelink.VisibleDetail{Max: 1, Truncated: true}},
			texts: []string{"a"}, keys: []string{}, partial: true,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := screenSelectorsFrom(tc.res)
			if !reflect.DeepEqual(got.Texts, tc.texts) || !reflect.DeepEqual(got.Keys, tc.keys) || got.Partial != tc.partial {
				t.Errorf("got %+v, want texts %v keys %v partial %v", got, tc.texts, tc.keys, tc.partial)
			}
		})
	}
}

func TestScreenSelectorsAreCapped(t *testing.T) {
	var texts []string
	for i := 0; i < maxSelectorItems+30; i++ {
		texts = append(texts, strings.Repeat("t", 1)+string(rune('a'+i%26))+strings.Repeat("z", i/26))
	}
	got := screenSelectorsFrom(probelink.VisibleSummaryResult{Texts: texts, Detail: &probelink.VisibleDetail{Max: 500}})
	if len(got.Texts) != maxSelectorItems || !got.Partial {
		t.Errorf("%d texts, partial %v", len(got.Texts), got.Partial)
	}
}

func TestGetScreenSelectorsNeedsAConnectionAndAnAgentThatReports(t *testing.T) {
	a := &App{ctx: context.Background()}
	if _, err := a.GetScreenSelectors(); err == nil || !strings.Contains(err.Error(), "not connected") {
		t.Errorf("no device: %v", err)
	}
	// an agent connection that cannot report the screen (the fake of the device view has no VisibleSummary)
	a.conn = &connection{client: &viewFakeClient{}, deviceID: "d", deviceName: "Phone", platform: device.PlatformAndroid}
	if _, err := a.GetScreenSelectors(); err == nil || !strings.Contains(err.Error(), "cannot list") {
		t.Errorf("agent without a summary: %v", err)
	}
	a.conn = &connection{client: &summaryFakeClient{err: errors.New("boom")}, deviceID: "d", deviceName: "Phone", platform: device.PlatformAndroid}
	if _, err := a.GetScreenSelectors(); err == nil || !strings.Contains(err.Error(), "could not be read") {
		t.Errorf("failing agent: %v", err)
	}
	a.conn = &connection{client: &summaryFakeClient{res: probelink.VisibleSummaryResult{Texts: []string{"Login"}, Keys: []string{"login_button"}}}, deviceID: "d", deviceName: "Phone", platform: device.PlatformAndroid}
	got, err := a.GetScreenSelectors()
	if err != nil || !reflect.DeepEqual(got.Texts, []string{"Login"}) || !reflect.DeepEqual(got.Keys, []string{"login_button"}) {
		t.Errorf("got %+v, %v", got, err)
	}
}
