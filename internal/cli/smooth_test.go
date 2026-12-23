package cli

import (
	"context"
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
