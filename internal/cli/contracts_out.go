package cli

import (
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/pact"
)

// contractsOut is the state of `probe test --contracts-out DIR` (FP-212): a Pact v3 file per provider, written from the HTTP exchanges
// of the tests that passed.
type contractsOut struct {
	dir     string
	builder *pact.Builder
}

// newContractsOut reads --contracts-out. It returns nil when the flag is not set. The consumer is the project name, the app id, or "app".
func newContractsOut(cmd *cobra.Command, cfg *config.Config) *contractsOut {
	dir, _ := cmd.Flags().GetString("contracts-out")
	if strings.TrimSpace(dir) == "" {
		return nil
	}
	consumer := cfg.Project.Name
	if strings.TrimSpace(consumer) == "" {
		consumer = cfg.Project.App
	}
	return &contractsOut{dir: dir, builder: pact.New(consumer)}
}

// Builder is nil-safe: a run without the flag adds nothing.
func (c *contractsOut) Builder() *pact.Builder {
	if c == nil {
		return nil
	}
	return c.builder
}

// Write writes the pact files and says what it wrote. A failed write is reported, never hidden, and does not change the run's verdict.
func (c *contractsOut) Write(w io.Writer) error {
	if c == nil {
		return nil
	}
	paths, err := c.builder.Write(c.dir)
	if err != nil {
		return err
	}
	sk := c.builder.Skipped()
	if len(paths) == 0 {
		statusWarn(w, "--contracts-out: no app request was recorded from a passed test (%s), so no pact was written", c.skippedText(sk))
		return nil
	}
	files, _ := c.builder.Files()
	for i, p := range paths {
		statusOK(w, "pact (v%s) written: %s (%d interaction(s), provider %s)", pact.SpecVersion, p, files[i].Interactions, files[i].Provider)
	}
	if t := c.skippedText(sk); t != "" {
		statusInfo(w, "left out of the pact: %s", t)
	}
	return nil
}

func (c *contractsOut) skippedText(s pact.Skipped) string {
	var parts []string
	add := func(n int, what string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, what))
		}
	}
	add(s.Mocked, "mocked")
	add(s.NoReply, "without a response")
	add(s.BadURL, "without an http(s) host")
	add(s.Duplicate, "repeated")
	add(s.BodyCut, "with a cut response body (written without a body)")
	add(s.NotJSON, "with a response body that is not JSON (written without a body)")
	return strings.Join(parts, ", ")
}
