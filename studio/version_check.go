package main

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// Studio and the agent in the app under test are released together, and the CLI says so when they differ (probelink.VersionMismatchWarning, the
// check `probe test` runs at connect). Studio runs the same check with its own version, and shows the warning when it connects; it never blocks a
// connection for a minor or patch difference, and a major difference is refused as it is in the CLI.

// releaseVersion is a version Studio can compare: a release (0.35.0, v0.35.0, 0.35.0-rc1). A development build ("dev") is not one.
var releaseVersion = regexp.MustCompile(`^v?\d+\.\d+`)

// checkVersion is the version Studio sends in the handshake: its own when it is a release, and "" for a development build or one that was
// built without a version, so that nothing is compared and no warning is made up (an unknown version is never a mismatch).
func checkVersion(v string) string {
	v = strings.TrimSpace(v)
	if !releaseVersion.MatchString(v) {
		return ""
	}
	return strings.TrimPrefix(v, "v")
}

// handshake is the connect-time ping plus the agent's capabilities and version, checked against Studio's own version. The warning is "" when
// the versions match or either is unknown.
func handshake(ctx context.Context, client probelink.ProbeClient, studioVersion string) (probelink.HandshakeResult, string, error) {
	v := checkVersion(studioVersion)
	hs, warning, err := probelink.CheckHandshakeResult(ctx, client, v)
	if err != nil {
		return hs, "", err
	}
	if warning != "" {
		warning = fmt.Sprintf("Studio v%s and the app's agent v%s are different versions. This combination is untested: if the connection or a step behaves in a way you cannot explain, use the same version on both sides first.", v, strings.TrimPrefix(hs.AgentVersion, "v"))
	}
	return hs, warning, nil
}

// StudioVersion is the version of this Studio, as About shows it: "dev" for a build without one.
func (a *App) StudioVersion() string {
	return strings.TrimPrefix(strings.TrimSpace(Version), "v")
}

// aboutMessage is the text of the About box: the version first.
func aboutMessage(version string) string {
	v := strings.TrimPrefix(strings.TrimSpace(version), "v")
	if v == "" {
		v = "dev"
	}
	return "Version " + v + "\n\nVisual ProbeScript test authoring with embedded device view.\n\nCopyright © 2026 Alpha Wave Systems"
}
