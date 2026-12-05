package runner

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

func TestValidAppIDAndLaunchArgs(t *testing.T) {
	for id, want := range map[string]bool{
		"com.example.app": true, "a": true, "com.ex_ample.App2": true,
		"": false, "1com.x": false, "com.x;rm": false, "com x": false, "../x": false, "com.x\n": false,
	} {
		if got := ValidAppID(id); got != want {
			t.Errorf("ValidAppID(%q) = %v, want %v", id, got, want)
		}
	}
	for _, tc := range []struct {
		name    string
		args    []string
		wantErr string
	}{
		{"none", nil, ""},
		{"fine", []string{"-flag", "value with space", "k=v"}, ""},
		{"empty", []string{"-a", ""}, "launch argument 2 is empty"},
		{"newline", []string{"a\nb"}, "control character"},
		{"nul", []string{"a\x00"}, "control character"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateLaunchArgs(tc.args)
			if (tc.wantErr == "") != (err == nil) || (err != nil && !strings.Contains(err.Error(), tc.wantErr)) {
				t.Fatalf("err = %v, want %q", err, tc.wantErr)
			}
		})
	}
}

func TestAndroidLaunchExtras(t *testing.T) {
	for _, tc := range []struct {
		name        string
		args        []string
		wantExtras  []string
		wantSkipped []string
	}{
		{"none", nil, nil, nil},
		{"key value", []string{"mode=fast"}, []string{"--es", "mode", "fast"}, nil},
		{"bare key is a true boolean", []string{"debug"}, []string{"--ez", "debug", "true"}, nil},
		{"value keeps its equals signs", []string{"url=a=b"}, []string{"--es", "url", "a=b"}, nil},
		{"empty value", []string{"k="}, []string{"--es", "k", ""}, nil},
		{"dotted key", []string{"com.x.flag=1"}, []string{"--es", "com.x.flag", "1"}, nil},
		{"ios style flag is skipped", []string{"-ui_test", "ok=1"}, []string{"--es", "ok", "1"}, []string{"-ui_test"}},
		{"key with a space is skipped", []string{"a b=1"}, nil, []string{"a b=1"}},
		{"key starting with a digit is skipped", []string{"1a"}, nil, []string{"1a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			extras, skipped := androidLaunchExtras(tc.args)
			if !reflect.DeepEqual(extras, tc.wantExtras) || !reflect.DeepEqual(skipped, tc.wantSkipped) {
				t.Fatalf("extras = %v skipped = %v; want %v and %v", extras, skipped, tc.wantExtras, tc.wantSkipped)
			}
		})
	}
}

func TestAllLaunchArgsKeepsConfigFirstAndDoesNotAlias(t *testing.T) {
	dc := &DeviceContext{LaunchArgs: []string{"-cfg"}}
	got := dc.allLaunchArgs([]string{"-step"})
	if !reflect.DeepEqual(got, []string{"-cfg", "-step"}) {
		t.Fatalf("got %v", got)
	}
	got[0] = "changed"
	if dc.LaunchArgs[0] != "-cfg" {
		t.Fatal("allLaunchArgs must not share the config slice")
	}
	if !reflect.DeepEqual((&DeviceContext{}).allLaunchArgs([]string{"x"}), []string{"x"}) {
		t.Fatal("no config arguments: only the step's")
	}
}

func TestForApp(t *testing.T) {
	dc := &DeviceContext{Serial: "emu-5554", Platform: device.PlatformAndroid, AppID: "com.example.app", AllowClearData: true, NoPrompt: true, LaunchArgs: []string{"-x"}}
	other, err := dc.ForApp(context.Background(), "com.other.app")
	if err != nil {
		t.Fatal(err)
	}
	if other.AppID != "com.other.app" || other.Serial != "emu-5554" || other.Platform != device.PlatformAndroid || !other.AllowClearData || !other.NoPrompt {
		t.Fatalf("ForApp = %+v", other)
	}
	if dc.AppID != "com.example.app" {
		t.Fatal("ForApp changed the original")
	}
	for _, bad := range []string{"", "com.x;reboot", "a b", "$(id)", "com.x\nrm"} {
		if _, err := dc.ForApp(context.Background(), bad); err == nil {
			t.Errorf("ForApp(%q) must be refused", bad)
		}
	}
}

// A keychain reset applies to an iOS simulator only: elsewhere it says so and does nothing (no Manager is needed to get there).
func TestClearKeychainSkipsOffSimulator(t *testing.T) {
	for _, dc := range []*DeviceContext{
		{Platform: device.PlatformAndroid},
		{Platform: device.PlatformIOS, IsPhysical: true},
	} {
		if err := dc.ClearKeychain(context.Background()); err != nil {
			t.Errorf("%+v: %v", dc.Platform, err)
		}
	}
}

func TestOpenAppShownAndIsOtherApp(t *testing.T) {
	for _, tc := range []struct {
		step parser.ActionStep
		want string
	}{
		{parser.ActionStep{Verb: parser.VerbOpen}, "open the app"},
		{parser.ActionStep{Verb: parser.VerbOpen, AppID: "com.x"}, `open the app "com.x"`},
		{parser.ActionStep{Verb: parser.VerbOpen, Args: []string{"-a", "b"}}, `open the app with "-a" "b"`},
		{parser.ActionStep{Verb: parser.VerbOpen, AppID: "com.x", Args: []string{"-a"}}, `open the app "com.x" with "-a"`},
	} {
		if got := openAppShown(tc.step); got != tc.want {
			t.Errorf("openAppShown = %q, want %q", got, tc.want)
		}
	}
	e := &Executor{deviceCtx: &DeviceContext{AppID: "com.example.app"}}
	for _, tc := range []struct {
		id   string
		want bool
	}{{"", false}, {"com.example.app", false}, {"com.other.app", true}} {
		if got := e.isOtherApp(parser.ActionStep{AppID: tc.id}); got != tc.want {
			t.Errorf("isOtherApp(%q) = %v, want %v", tc.id, got, tc.want)
		}
	}
}

// With no device (cloud mode) the new steps skip with a warning instead of failing, and bad arguments or app ids are refused before any device call.
func TestLaunchStepsCloudModeAndValidation(t *testing.T) {
	ctx := context.Background()
	e := &Executor{vars: map[string]string{}}
	for _, src := range []string{
		`open the app with "-flag"`, `open the app "com.other.app"`, `kill the app "com.other.app"`, `clear app data "com.other.app"`, `clear keychain`,
	} {
		prog, err := parser.ParseFile("test \"t\"\n  " + src + "\n")
		if err != nil {
			t.Fatalf("%s: %v", src, err)
		}
		if src == `kill the app "com.other.app"` {
			continue // `kill` closes the client first: covered by the app id test below
		}
		if err := e.dispatchStep(ctx, nil, prog.Tests[0].Body[0]); err != nil {
			t.Errorf("%s in cloud mode: %v", src, err)
		}
	}
	if _, err := e.openAppStep(ctx, parser.ActionStep{Verb: parser.VerbOpen, Args: []string{"bad\narg"}}); err == nil {
		t.Error("an argument with a newline must be refused")
	}
	e.deviceCtx = &DeviceContext{AppID: "com.example.app"}
	if _, err := e.otherAppStep(ctx, parser.ActionStep{Verb: parser.VerbClearAppData, AppID: "com.x;reboot"}); err == nil {
		t.Error("an app id with a shell character must be refused")
	}
	if handled, err := e.otherAppStep(ctx, parser.ActionStep{Verb: parser.VerbKill, AppID: "com.example.app"}); handled || err != nil {
		t.Errorf("naming the app under test is the plain step: handled=%v err=%v", handled, err)
	}
}

func TestForegroundAppStepInCloudModeSkips(t *testing.T) {
	e := &Executor{vars: map[string]string{}}
	if err := e.runAction(context.Background(), parser.ActionStep{Verb: parser.VerbForegroundApp}); err != nil {
		t.Fatalf("cloud mode must skip, got %v", err)
	}
	if got := e.stepDescription(parser.ActionStep{Verb: parser.VerbForegroundApp}); got != "bring the app to the foreground" {
		t.Errorf("description = %q", got)
	}
}

// TestReconnectReportsLaunchArgsToTheAgent: after a relaunch with arguments, the new connection tells the agent what the OS was given, over the
// websocket and over HTTP; with no arguments nothing is sent.
func TestReconnectReportsLaunchArgsToTheAgent(t *testing.T) {
	for _, useHTTP := range []bool{false, true} {
		for _, tc := range []struct {
			name string
			args []string
			want string // "" = nothing is sent
		}{
			{"arguments", []string{"-ui_test", "mode=fast"}, `{"args":["-ui_test","mode=fast"]}`},
			{"none", nil, ""},
		} {
			name := tc.name + "/ws"
			if useHTTP {
				name = tc.name + "/http"
			}
			t.Run(name, func(t *testing.T) {
				agent := fakeAgent{version: "0.34.0", launchArgs: make(chan probelink.Request, 4)}
				dc := reconnectTestContext(serveFakeAgent(t, agent, useHTTP), useHTTP)
				dc.launchedWith = tc.args
				client, err := dc.ReconnectWithToken(context.Background(), "0123456789abcdef0123456789abcdef")
				if err != nil {
					t.Fatal(err)
				}
				defer client.Close()
				select {
				case req := <-agent.launchArgs:
					if tc.want == "" {
						t.Fatalf("nothing must be sent, got %s", req.Params)
					}
					if string(req.Params) != tc.want {
						t.Errorf("params = %s, want %s", req.Params, tc.want)
					}
				default:
					if tc.want != "" {
						t.Fatal("the agent was not told the launch arguments")
					}
				}
			})
		}
	}
}

func TestReportLaunchArgsIgnoresAnAgentThatDoesNotKnowTheMethod(t *testing.T) {
	dc := &DeviceContext{launchedWith: []string{"a=1"}}
	dc.ReportLaunchArgs(context.Background(), failingClient{}) // must not panic or fail the step
	dc.ReportLaunchArgs(context.Background(), nil)
}

type failingClient struct{ probelink.ProbeClient }

func (failingClient) Call(context.Context, string, any) (json.RawMessage, error) {
	return nil, errors.New("method not found")
}
