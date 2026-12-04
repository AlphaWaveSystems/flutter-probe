package cli

import (
	"strings"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// registerTagFlags adds the tag filters of `probe test`. Each takes comma-separated tags and may be repeated; every
// tag listed, in any of the occurrences, is an OR (as in Maestro). --tag is the older name of --include-tags and is
// kept: the two are merged.
func registerTagFlags(f *pflag.FlagSet) {
	f.StringSlice("include-tags", nil, "run only tests carrying any of these tags (comma-separated, repeatable, e.g. smoke,critical); overrides defaults.include_tags of probe.yaml")
	f.StringSliceP("tag", "t", nil, "same as --include-tags (kept for existing scripts)")
	f.StringSlice("exclude-tags", nil, "skip tests carrying any of these tags (comma-separated, repeatable, e.g. wip,slow); applied after the include tags; overrides defaults.exclude_tags of probe.yaml")
}

// resolveTagFilters returns the tags a run includes and excludes. A flag given on the command line replaces the
// probe.yaml list of its kind as a whole (an empty value clears it); without the flag the probe.yaml list applies.
func resolveTagFilters(cmd *cobra.Command, cfg *config.Config) (include, exclude []string) {
	fl := cmd.Flags()
	if fl.Changed("include-tags") || fl.Changed("tag") {
		a, _ := fl.GetStringSlice("include-tags")
		b, _ := fl.GetStringSlice("tag")
		include = cleanTags(append(a, b...))
	} else if cfg != nil {
		include = cleanTags(cfg.Defaults.IncludeTags)
	}
	if fl.Changed("exclude-tags") {
		a, _ := fl.GetStringSlice("exclude-tags")
		exclude = cleanTags(a)
	} else if cfg != nil {
		exclude = cleanTags(cfg.Defaults.ExcludeTags)
	}
	return include, exclude
}

// splitTags splits a comma-separated tag list, trims every tag and drops the empty ones; nil when nothing is left.
func splitTags(s string) []string {
	var tags []string
	for _, t := range strings.Split(s, ",") {
		if t = strings.TrimSpace(t); t != "" {
			tags = append(tags, t)
		}
	}
	return tags
}

// cleanTags applies splitTags to every entry of a list.
func cleanTags(in []string) []string {
	var out []string
	for _, entry := range in {
		out = append(out, splitTags(entry)...)
	}
	return out
}
