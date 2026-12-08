package mcp

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/shotname"
)

// The MCP take_screenshot tool receives a name from the client. That name goes into a ProbeScript step, into a file glob and into the answer, so it is cleaned once, here, before any of the three uses it, and the same
// cleaned name is used for all of them. The picture that comes back is bounded in size, because it travels to the client as base64 inside one JSON message.
const (
	mcpDefaultShotName = "mcp_capture"
	// maxScreenshotBytes is the largest PNG sent to the client as it is; a bigger one is scaled down first.
	maxScreenshotBytes = 2 << 20
	// maxScreenshotDim is the longest side of a picture sent to the client.
	maxScreenshotDim = 2000
	// maxScreenshotSourceBytes and maxScreenshotSourcePixels bound what is read and decoded at all.
)

// Variables only so that a test can lower them. maxScreenshotSourcePixels bounds what is decoded at all; maxScreenshotDecodedBytes bounds the memory a decode may take, estimated from the header before anything
// is decoded (width x height x bytes per pixel).
var (
	// maxScreenshotSourceBytes bounds what is read of a picture file.
	maxScreenshotSourceBytes  = int64(64 << 20)
	maxScreenshotSourcePixels = 25_000_000
	maxScreenshotDecodedBytes = int64(256 << 20)
)

// mcpShotName turns the client's name into a plain file-name fragment: the runner's cleaning (separators, control and direction characters, "..", length), and then every character that has a meaning in a
// ProbeScript string or in a file glob ( " ' ` $ < > { } * ? [ ] ) becomes "_". An empty name is the default. A name that needs none of this is returned unchanged.
func mcpShotName(raw string) string {
	if strings.TrimSpace(raw) == "" {
		return mcpDefaultShotName
	}
	return strings.Map(func(r rune) rune {
		if strings.ContainsRune("\"'`$<>{}*?[]", r) {
			return '_'
		}
		return r
	}, shotname.Clean(raw))
}

// mcpShotScript is the script that takes the picture: one test with one take screenshot step. name must come from mcpShotName.
func mcpShotScript(name string) string {
	return fmt.Sprintf("test \"mcp screenshot\"\n  take screenshot \"%s\"\n", name)
}

// findMCPScreenshot returns the newest picture of that name in dir, opened once. A picture is a regular file called exactly <name>_<digits>.png (so another name that starts with <name>_ does not match), not a
// symbolic link, whose real path is inside dir, and not older than since (the moment the capture step started, so a failed capture does not return a stale file). The newest is the one with the largest number in its
// name, which is the app's millisecond stamp. The folder itself must not be a symbolic link. The file is opened once and checked on the open handle (same file as the one listed, a regular file), and read from it.
func findMCPScreenshot(dir, name string, since time.Time) (*os.File, string, error) {
	if fi, err := os.Lstat(dir); err != nil || !fi.IsDir() {
		return nil, "", fmt.Errorf("the screenshot folder is missing or is not a plain folder")
	}
	realDir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, "", fmt.Errorf("screenshot folder: %w", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, "", err
	}
	pattern := regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `_([0-9]{1,20})\.png$`)
	type cand struct {
		path  string
		stamp uint64
		info  os.FileInfo
	}
	var best *cand
	for _, e := range entries {
		m := pattern.FindStringSubmatch(e.Name())
		if m == nil {
			continue
		}
		stamp, err := strconv.ParseUint(m[1], 10, 64)
		if err != nil {
			continue
		}
		path := filepath.Join(dir, e.Name())
		fi, err := os.Lstat(path)
		if err != nil || !fi.Mode().IsRegular() || fi.ModTime().Before(since.Add(-captureSlack)) {
			continue
		}
		real, err := filepath.EvalSymlinks(path)
		if err != nil {
			continue
		}
		rel, err := filepath.Rel(realDir, real)
		if err != nil || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
			continue
		}
		if best == nil || stamp > best.stamp {
			best = &cand{path: path, stamp: stamp, info: fi}
		}
	}
	if best == nil {
		return nil, "", fmt.Errorf("no picture named %q was found", name)
	}
	f, err := openPicture(best.path)
	if err != nil {
		return nil, "", err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() || !os.SameFile(fi, best.info) {
		f.Close()
		return nil, "", fmt.Errorf("the picture changed while it was being opened")
	}
	return f, best.path, nil
}

// openPicture opens a picture file; a variable only so that a test can see it is the non-blocking open that is used.
var openPicture = openNoBlock

// captureSlack is how much older than the start of the capture a picture's modification time may be and still count as the capture's: some file systems keep time to one or two seconds, and a fresh file must not be
// reported as not found. A stale picture inside this window could be returned; the file name's stamp and the exact-name match keep that to a picture of the same name taken in the last two seconds.
const captureSlack = 2 * time.Second

// readAtMost reads all of r, and fails when r holds more than limit bytes (a file that grew after it was measured).
func readAtMost(r io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(raw)) > limit {
		return nil, fmt.Errorf("the picture grew past %d MB while it was being read and was not sent", limit>>20)
	}
	return raw, nil
}

// boundedScreenshot reads a PNG for the client. A picture within maxScreenshotBytes and maxScreenshotDim is returned as the file has it. A bigger one is scaled down (area average, standard library only) until
// both limits hold; the note says so. A file that is too large to read, or too many pixels to decode, is refused.
func boundedScreenshot(f *os.File) (data []byte, note string, err error) {
	fi, err := f.Stat()
	if err != nil {
		return nil, "", err
	}
	if fi.Size() > maxScreenshotSourceBytes {
		return nil, "", fmt.Errorf("the picture is larger than %d MB and was not sent", maxScreenshotSourceBytes>>20)
	}
	raw, err := readAtMost(f, maxScreenshotSourceBytes)
	if err != nil {
		return nil, "", err
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("the file is not a PNG picture")
	}
	if len(raw) <= maxScreenshotBytes && cfg.Width <= maxScreenshotDim && cfg.Height <= maxScreenshotDim {
		return raw, "", nil
	}
	if cfg.Width <= 0 || cfg.Height <= 0 || cfg.Width*cfg.Height > maxScreenshotSourcePixels || decodedBytes(cfg) > maxScreenshotDecodedBytes {
		return nil, "", fmt.Errorf("the picture is %dx%d, too large to scale down, and was not sent", cfg.Width, cfg.Height)
	}
	img, err := png.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil, "", fmt.Errorf("the picture could not be read: %w", err)
	}
	dim := maxScreenshotDim
	for attempt := 0; attempt < 5; attempt++ {
		small := scaleToFit(img, dim)
		var buf bytes.Buffer
		if err := png.Encode(&buf, small); err != nil {
			return nil, "", err
		}
		if buf.Len() <= maxScreenshotBytes {
			b := small.Bounds()
			return buf.Bytes(), fmt.Sprintf("scaled down from %dx%d to %dx%d", cfg.Width, cfg.Height, b.Dx(), b.Dy()), nil
		}
		dim = dim * 3 / 4
	}
	return nil, "", fmt.Errorf("the picture is still larger than %d MB after scaling down and was not sent", maxScreenshotBytes>>20)
}

// scaleToFit returns img scaled so its longer side is at most dim, by averaging the source pixels that fall in each target pixel. A picture already within dim is returned as an RGBA copy.
func scaleToFit(img image.Image, dim int) *image.RGBA {
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	nw, nh := w, h
	if w > dim || h > dim {
		if w >= h {
			nw, nh = dim, max(1, h*dim/w)
		} else {
			nw, nh = max(1, w*dim/h), dim
		}
	}
	out := image.NewRGBA(image.Rect(0, 0, nw, nh))
	for y := 0; y < nh; y++ {
		y0, y1 := y*h/nh, max(y*h/nh+1, (y+1)*h/nh)
		for x := 0; x < nw; x++ {
			x0, x1 := x*w/nw, max(x*w/nw+1, (x+1)*w/nw)
			var r, g, bl, a, n uint64
			for yy := y0; yy < y1; yy++ {
				for xx := x0; xx < x1; xx++ {
					cr, cg, cb, ca := img.At(b.Min.X+xx, b.Min.Y+yy).RGBA()
					r, g, bl, a, n = r+uint64(cr), g+uint64(cg), bl+uint64(cb), a+uint64(ca), n+1
				}
			}
			out.Set(x, y, color.RGBA64{uint16(r / n), uint16(g / n), uint16(bl / n), uint16(a / n)})
		}
	}
	return out
}

// decodedBytes estimates the memory a decode of the picture takes, from its header: 8 bytes a pixel for 16-bit colour, 4 for the rest.
func decodedBytes(cfg image.Config) int64 {
	per := int64(4)
	switch cfg.ColorModel {
	case color.RGBA64Model, color.NRGBA64Model, color.Gray16Model:
		per = 8
	}
	return int64(cfg.Width) * int64(cfg.Height) * per
}

// screenshotSourceFlag is the probe test flag for the take_screenshot source parameter: empty for the default, an error for a value that is not one of
// auto, device, app (FP-278).
func screenshotSourceFlag(source string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(source)); v {
	case "":
		return "", nil
	case "auto", "device", "app":
		return "--screenshot-source " + v, nil
	default:
		return "", fmt.Errorf("source %q is not one of auto, device or app", source)
	}
}

// ansiRE matches the color codes in the output of probe test.
var ansiRE = regexp.MustCompile(`\x1b\[[0-9;]*m`)

// screenshotSourceCaption reads what the picture shows from the output of the screenshot run: the line a take screenshot step prints (a camera mark, the
// file, the kind of picture and a note). It returns " - " and that text for the caption, or "" when the output has no such line (an older probe).
func screenshotSourceCaption(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(ansiRE.ReplaceAllString(line, ""))
		if !strings.HasPrefix(line, "\U0001F4F7") {
			continue
		}
		text := strings.TrimSpace(strings.TrimPrefix(line, "\U0001F4F7"))
		if i := strings.Index(text, ": "); i >= 0 {
			text = "this picture is " + text[i+2:]
		}
		return " - " + text
	}
	return ""
}

// redactRefusal is how the output of a capture run says that the ai.redact rules could not be applied and no picture was saved (runner.RedactNotReturned;
// a test holds the two equal).
const redactRefusal = "the screenshot was not returned to the AI session"

// screenshotFrameFile is the file the take screenshot step says it saved, read from the same line as screenshotSourceCaption: "" when the output has no such
// line.
func screenshotFrameFile(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(ansiRE.ReplaceAllString(line, ""))
		if !strings.HasPrefix(line, "\U0001F4F7") {
			continue
		}
		text := strings.TrimSpace(strings.TrimPrefix(line, "\U0001F4F7"))
		text = strings.TrimSpace(strings.TrimPrefix(text, "screenshot "))
		if i := strings.Index(text, ": "); i >= 0 {
			return text[:i]
		}
	}
	return ""
}

// embeddedPictureRE matches a picture embedded in a text as a data: URI (the HTML report does this for its screenshots).
var embeddedPictureRE = regexp.MustCompile(`data:image/[a-zA-Z0-9.+-]+;base64,[A-Za-z0-9+/=]+`)

// embeddedPictureOmitted stands in the text for a picture that is not returned.
const embeddedPictureOmitted = "[picture omitted: ai.redact rules are set in probe.yaml, and a report's pictures are not redacted]"
