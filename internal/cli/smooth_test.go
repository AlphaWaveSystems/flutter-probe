package cli

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
	"github.com/spf13/cobra"
)

func TestSmoothContext(t *testing.T) {
	old := probelink.HandshakeResult{} // an agent without the capability: warned about only on a smooth run
	for _, tc := range []struct {
		name          string
		flag, setting bool
	}{{"neither", false, false}, {"flag", true, false}, {"probe.yaml", false, true}, {"both", true, true}} {
		cmd := &cobra.Command{}
		cmd.Flags().Bool("smooth", false, "")
		if tc.flag {
			if err := cmd.Flags().Set("smooth", "true"); err != nil {
				t.Fatal(err)
			}
		}
		cfg := &config.Config{}
		cfg.Defaults.Smooth = tc.setting
		ctx := smoothContext(context.Background(), cmd, cfg)
		if got := probelink.SmoothWarning(ctx, old) != ""; got != (tc.flag || tc.setting) {
			t.Errorf("%s: smooth = %v", tc.name, got)
		}
	}
}

// TestProbeTestSendsSmoothToTheAgent runs the real command against a fake agent: the flag must reach the tap the agent gets.
func TestProbeTestSendsSmoothToTheAgent(t *testing.T) {
	for _, smooth := range []bool{true, false} {
		if err := testCmd.Flags().Set("smooth", strconv.FormatBool(smooth)); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = testCmd.Flags().Set("smooth", "false") })
		var mu sync.Mutex
		var taps []string
		_, err := runTestWithFakeAndroid(t, fakeAndroidOptions{
			runAsToken: "run-as-token-0123456789abcdef0123456789",
			serveAgent: true,
			onRequest: func(r probelink.Request) {
				if r.Method == probelink.MethodTap {
					mu.Lock()
					taps = append(taps, string(r.Params))
					mu.Unlock()
				}
			},
		})
		mu.Lock()
		if len(taps) != 1 || strings.Contains(taps[0], `"smooth":true`) != smooth {
			t.Errorf("smooth=%v: the agent got taps %q (run error: %v)", smooth, taps, err)
		}
		mu.Unlock()
	}
}
