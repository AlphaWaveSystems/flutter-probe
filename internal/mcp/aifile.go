package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/config"
)

// FP-322: a tool that returns the text of a file hands it to the AI session that called the tool. A file can hold a picture of the app's screen: a failure
// frame is saved raw and the HTML report embeds it as a data: URI, a recording or a client's own file can be a PNG. None of these pictures went through the
// ai.redact rules, so when rules apply to the project, or when it cannot be told whether they do, the picture is not returned: a data: URI in the text
// is left out, and a file that is a picture is refused.
//
// fileTextForAI is the one function every tool that returns the text of a file goes through (read_test, get_report with and without a path, record). A new
// tool that returns file content must call it; the test of the tool list (TestEveryToolThatReturnsFileTextUsesTheSharedFunction) says which tools do.

// defaultConfigFile is the config the CLI reads when it is not given --config.
const defaultConfigFile = "probe.yaml"

// maxConfigBytes bounds a config file read to decide whether rules apply: a report names its config file, and the name is not trusted.
const maxConfigBytes = 1 << 20

// embeddedPictureRE matches a picture embedded in a text as a data: URI: base64 (which may be wrapped over lines, or written with \n escapes in JSON) or percent-
// encoded. The HTML report writes its screenshots this way.
var embeddedPictureRE = regexp.MustCompile(`(?i)data:image/[a-z0-9.+-]+(?:;[a-z0-9=.+-]+)*;base64,(?:\\[nrt]|[a-z0-9+/=_%\s-])*|data:image/[a-z0-9.+-]+(?:;[a-z0-9=.+-]+)*,[^\s"'()<>\\]*`)

// embeddedPictureOmitted stands in the text for a picture that is not returned.
const embeddedPictureOmitted = "[picture omitted: ai.redact rules apply to this project, and a picture inside a file is not redacted]"

// pictureGuard says whether pictures are kept from the AI session, and why: rules apply, or the config that says whether they do cannot be read.
type pictureGuard struct {
	on  bool
	why string // the reason, with the config file it is about
}

// configGuard looks at one config file, as the CLI reads it (config.LoadFile): rules in it, a file that cannot be read or does not hold a valid config, or (for
// a file other than the default one, which is named by a report or found next to probe.yaml) a file that is not there, put the guard on. A missing probe.yaml
// is the built-in defaults, as it is for the CLI, and has no rules.
func configGuard(file string) pictureGuard {
	if file != defaultConfigFile {
		fi, err := os.Stat(file)
		switch {
		case err != nil:
			return pictureGuard{true, file + " cannot be read, so it is not known whether ai.redact rules apply"}
		case !fi.Mode().IsRegular() || fi.Size() > maxConfigBytes:
			return pictureGuard{true, file + " is not a config file that can be read, so it is not known whether ai.redact rules apply"}
		}
	}
	cfg, err := config.LoadFile(file)
	if err != nil || cfg == nil {
		return pictureGuard{true, file + " cannot be read, so it is not known whether ai.redact rules apply"}
	}
	if len(cfg.AI.Redact) > 0 {
		return pictureGuard{true, "ai.redact rules are set in " + file}
	}
	return pictureGuard{}
}

// projectConfigFiles are the config files of the working directory: probe.yaml and the per-platform files (probe.ios.yaml, probe.android.yaml, any
// probe.<name>.yaml), in name order. The CLI reads only probe.yaml unless it is given --config, so a run may have used any of them.
func projectConfigFiles() []string {
	files := []string{defaultConfigFile}
	more, _ := filepath.Glob("probe.*.yaml")
	sort.Strings(more)
	return append(files, more...)
}

// anyConfigGuard puts the guard on when any of the files does.
func anyConfigGuard(files ...string) pictureGuard {
	for _, f := range files {
		if g := configGuard(f); g.on {
			return g
		}
	}
	return pictureGuard{}
}

// reportConfigFile is the config file a JSON report says its run used (metadata.config_file), or "" when the text is not such a report.
func reportConfigFile(data []byte) string {
	if t := strings.TrimLeft(string(data), " \t\r\n"); !strings.HasPrefix(t, "{") {
		return ""
	}
	var r struct {
		Metadata *struct {
			ConfigFile string `json:"config_file"`
		} `json:"metadata"`
	}
	if json.Unmarshal(data, &r) != nil || r.Metadata == nil {
		return ""
	}
	return r.Metadata.ConfigFile
}

// guardForFile is the guard for the text of a file that is about to be returned. The rules that applied to the run that made a file are only known for a JSON
// report, which names its config file; for any other file (an HTML report, a client's file) they are not, so every config file of the project folder is looked at
// as well, and the guard is on when any of them has rules or cannot be read. A project with no ai.redact rules in any of them, and a report that names no
// other file, returns the file as it always did.
func guardForFile(data []byte) pictureGuard {
	files := projectConfigFiles()
	if named := reportConfigFile(data); named != "" && named != defaultConfigFile {
		files = append(files, named)
	}
	return anyConfigGuard(files...)
}

// pictureExtensions are the names of picture files.
var pictureExtensions = map[string]bool{
	".png": true, ".jpg": true, ".jpeg": true, ".gif": true, ".webp": true, ".bmp": true, ".tif": true, ".tiff": true, ".heic": true, ".heif": true, ".ico": true, ".avif": true,
}

// isPictureFile reports whether the file is a picture, by its name or by what is in it.
func isPictureFile(path string, data []byte) bool {
	if pictureExtensions[strings.ToLower(filepath.Ext(path))] {
		return true
	}
	return strings.HasPrefix(http.DetectContentType(data), "image/")
}

// fileTextForAI is the text of a file as it may be returned to the AI session: the file as it is when no ai.redact rules apply, with the embedded pictures left
// out when they do (or when it is not known), and an error for a file that is a picture.
func fileTextForAI(path string, data []byte) (string, error) {
	g := guardForFile(data)
	if !g.on {
		return string(data), nil
	}
	if isPictureFile(path, data) {
		return "", fmt.Errorf("%s is a picture, and %s: it is not returned to the AI session (a picture read as a file is not redacted)", filepath.Base(path), g.why)
	}
	return embeddedPictureRE.ReplaceAllString(string(data), embeddedPictureOmitted), nil
}

// screenshotPlan decides what the capture run of take_screenshot is asked to do. The run reads probe.yaml of the working directory (take_screenshot passes
// no --config, and probe never picks probe.<platform>.yaml by itself), so those are the rules that redact the picture. Rules in probe.yaml, or a probe.yaml
// that cannot be read, turn redaction on for the run. With no rules there the run is started as it was before FP-322, with any probe binary. Rules, or a
// file that cannot be read, in another config file of the folder are rules the run would not apply: the picture would go out un-redacted, so there is no
// picture and the answer says where the rules are.
func screenshotPlan() (redact bool, refuse string) {
	if g := configGuard(defaultConfigFile); g.on {
		return true, ""
	}
	if g := anyConfigGuard(projectConfigFiles()[1:]...); g.on {
		return false, "Screenshot not returned: " + g.why + ", but the capture run reads probe.yaml (take_screenshot passes no --config, and probe uses probe.<platform>.yaml only when it is given --config), so the picture would not be redacted. Put the rules in probe.yaml, or take the picture with `probe test --config <file>` and read the saved file yourself."
	}
	return false, ""
}
