// Package buildversion identifies tagged go install builds without overriding release linker flags.
package buildversion

import (
	"regexp"
	"runtime/debug"
	"strings"
)

const modulePath = "github.com/alphawavesystems/flutter-probe"

var moduleVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+\.[0-9]+(?:[-+][A-Za-z0-9.+-]+)?$`)

// Resolve returns the injected version when present. A local build or a replaced module stays
// dev: neither is proof that the binary is the tagged source in its main module's build info.
func Resolve(injected string, info *debug.BuildInfo) string {
	if injected != "dev" || info == nil || info.Main.Path != modulePath || info.Main.Replace != nil {
		return injected
	}
	// Local builds can carry a derived pseudo-version (and +dirty) instead of
	// (devel). VCS metadata identifies that source checkout, not a proxy install.
	for _, setting := range info.Settings {
		if setting.Key == "vcs.revision" || setting.Key == "vcs.modified" {
			return injected
		}
	}
	if !moduleVersion.MatchString(info.Main.Version) {
		return injected
	}
	return strings.TrimPrefix(info.Main.Version, "v")
}

// Current reads the executable's Go build metadata once at entry.
func Current(injected string) string {
	info, _ := debug.ReadBuildInfo()
	return Resolve(injected, info)
}
