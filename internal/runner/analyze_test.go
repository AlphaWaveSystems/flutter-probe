package runner

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/config"
	"github.com/alphawavesystems/flutter-probe/internal/parser"
	"github.com/alphawavesystems/flutter-probe/internal/probelink"
)

// reviewEndpoint is a fake OpenAI-compatible endpoint that stands in for the user's model. It decodes the screenshot it is
// sent and records what it saw, and answers with a spelling finding for the known typo "Welcom".
type reviewEndpoint struct {
	srv      *httptest.Server
	calls    atomic.Int32
	images   []image.Image
	requests []map[string]any
	reply    string // the content of the answer; default: the typo finding
}

const typoReply = `{"findings":[{"category":"spelling","text":"\"Welcom\" is misspelled; it should be \"Welcome\"."}]}`

func newReviewEndpoint(t *testing.T) *reviewEndpoint {
	t.Helper()
	ep := &reviewEndpoint{reply: typoReply}
	ep.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ep.calls.Add(1)
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		ep.requests = append(ep.requests, body)
		raw, _ := json.Marshal(body)
		const marker = "data:image/png;base64,"
		if i := strings.Index(string(raw), marker); i >= 0 {
			b64 := string(raw)[i+len(marker):]
			b64 = b64[:strings.IndexByte(b64, '"')]
			if data, err := base64.StdEncoding.DecodeString(b64); err == nil {
				if img, err := png.Decode(bytes.NewReader(data)); err == nil {
					ep.images = append(ep.images, img)
				}
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{"content": ep.reply}}}})
	}))
	t.Cleanup(ep.srv.Close)
	return ep
}

func (ep *reviewEndpoint) aiConfig() config.AIConfig {
	return config.AIConfig{Provider: "local", Endpoint: ep.srv.URL + "/v1", Model: "fixture-model"}
}

// failingSeeClient makes `see` fail, so a test fails.
type failingSeeClient struct{ *fakeAIClient }

func (failingSeeClient) See(ctx context.Context, p probelink.SeeParams) error {
	return errors.New("not on screen")
}

func analyzeRunner(t *testing.T, client probelink.ProbeClient, ai config.AIConfig, opts RunOptions) *Runner {
	t.Helper()
	old := redactedScreenshotDir
	redactedScreenshotDir = t.TempDir()
	t.Cleanup(func() { redactedScreenshotDir = old })
	cfg := &config.Config{Reports: t.TempDir(), AI: ai}
	opts.Timeout = 5e9
	return New(cfg, client, nil, opts)
}

func runFixture(t *testing.T, r *Runner, src string) []TestResult {
	t.Helper()
	prog, err := parser.ParseFile(src)
	if err != nil {
		t.Fatalf("fixture does not parse: %v", err)
	}
	results, err := r.runTest(context.Background(), prog, prog.Tests[0], "welcome.probe")
	if err != nil {
		t.Fatal(err)
	}
	return results
}

const welcomeFixture = "test \"welcome\"\n  see \"Welcom\"\n  tap \"Continue\"\n"

// The fixture screen has a known typo ("Welcom"). A passing test is reviewed: the endpoint is called once with the screenshot,
// the finding lands on the test result, and the result is still a pass.
func TestAnalyzeReviewsFinalScreenOfPassingTest(t *testing.T) {
	ep := newReviewEndpoint(t)
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t)}
	r := analyzeRunner(t, client, ep.aiConfig(), RunOptions{Analyze: true})

	res := runFixture(t, r, welcomeFixture)[0]
	if !res.Passed {
		t.Fatalf("the test must still pass: %v", res.Error)
	}
	if got := ep.calls.Load(); got != 1 {
		t.Fatalf("endpoint called %d times, want 1", got)
	}
	if len(res.Analysis) != 1 || res.Analysis[0].Label != "final screen" {
		t.Fatalf("analysis = %+v", res.Analysis)
	}
	f := res.Analysis[0].Findings
	if len(f) != 1 || f[0].Category != "spelling" || !strings.Contains(f[0].Text, "Welcom") {
		t.Fatalf("findings = %+v", f)
	}
	if res.Analysis[0].Image == "" {
		t.Error("the review keeps the screenshot the model saw")
	}
}

// ai.redact: the model gets the screenshot with the redacted widget blacked out, never the original.
func TestAnalyzeSendsTheRedactedScreenshot(t *testing.T) {
	ep := newReviewEndpoint(t)
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t), bounds: probelink.BoundsResult{X: 0, Y: 0, Width: 10, Height: 10}, viewW: 20, viewH: 20} // ratio 1
	cfg := ep.aiConfig()
	cfg.Redact = []config.RedactRule{{Selector: "#card_number"}}
	r := analyzeRunner(t, client, cfg, RunOptions{Analyze: true})

	res := runFixture(t, r, welcomeFixture)[0]
	if len(ep.images) != 1 {
		t.Fatalf("endpoint received %d images, want 1", len(ep.images))
	}
	img := ep.images[0]
	if _, _, _, a := img.At(5, 5).RGBA(); a == 0 {
		t.Fatal("pixel inside the redacted region is transparent")
	}
	if r, g, b, _ := img.At(5, 5).RGBA(); r != 0 || g != 0 || b != 0 {
		t.Errorf("a pixel inside the redacted widget reached the model: %v %v %v", r, g, b)
	}
	if r, _, _, _ := img.At(15, 15).RGBA(); r == 0 {
		t.Error("the area outside the redacted widget must be sent as it is")
	}
	if len(client.boundsCalls) != 1 {
		t.Errorf("redact selector resolved %d times, want 1", len(client.boundsCalls))
	}
	// The report image is the redacted file, not the original screenshot.
	if res.Analysis[0].Image == client.screenshotPath {
		t.Error("the report would show the original screenshot, not the redacted one")
	}
}

// Off by default: with Analyze unset a passing test sends nothing, even with a model configured.
func TestAnalyzeOffSendsNothing(t *testing.T) {
	ep := newReviewEndpoint(t)
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t)}
	r := analyzeRunner(t, client, ep.aiConfig(), RunOptions{})

	res := runFixture(t, r, welcomeFixture)[0]
	if !res.Passed || len(res.Analysis) != 0 || ep.calls.Load() != 0 {
		t.Fatalf("passed=%v analysis=%v calls=%d", res.Passed, res.Analysis, ep.calls.Load())
	}
}

// Nothing is sent for a failing test: the review is of a passing run.
func TestAnalyzeSkipsFailedTest(t *testing.T) {
	ep := newReviewEndpoint(t)
	client := failingSeeClient{&fakeAIClient{screenshotPath: writeSolidPNGFixture(t)}}
	r := analyzeRunner(t, client, ep.aiConfig(), RunOptions{Analyze: true})

	res := runFixture(t, r, welcomeFixture)[0]
	if res.Passed {
		t.Fatal("the fixture must fail")
	}
	if len(res.Analysis) != 0 || ep.calls.Load() != 0 {
		t.Fatalf("analysis=%v calls=%d", res.Analysis, ep.calls.Load())
	}
}

// --analyze-steps: a screen after each step; a screen the model already saw is not sent twice.
func TestAnalyzeStepsReviewsEachStepOnce(t *testing.T) {
	ep := newReviewEndpoint(t)
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t)} // the same pixels every time
	r := analyzeRunner(t, client, ep.aiConfig(), RunOptions{Analyze: true, AnalyzeSteps: true})

	res := runFixture(t, r, welcomeFixture)[0]
	if got := ep.calls.Load(); got != 1 {
		t.Fatalf("identical screens must be sent once, endpoint called %d times", got)
	}
	if len(res.Analysis) != 1 || !strings.HasPrefix(res.Analysis[0].Label, "after step 1") {
		t.Fatalf("analysis = %+v", res.Analysis)
	}
}

// A model that is down never fails the test and is asked once, not once per step.
func TestAnalyzeEndpointDownIsRecordedNotFatal(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		http.Error(w, "down", http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t)}
	r := analyzeRunner(t, client, config.AIConfig{Provider: "local", Endpoint: srv.URL + "/v1", Model: "m"}, RunOptions{Analyze: true, AnalyzeSteps: true})

	res := runFixture(t, r, welcomeFixture)[0]
	if !res.Passed {
		t.Fatalf("a failing review must not fail the test: %v", res.Error)
	}
	if calls.Load() != 1 {
		t.Errorf("endpoint called %d times after it failed, want 1", calls.Load())
	}
	if len(res.Analysis) != 1 || res.Analysis[0].Err == "" || len(res.Analysis[0].Findings) != 0 {
		t.Fatalf("analysis = %+v", res.Analysis)
	}
}

// A text-only model cannot review pixels: recorded as not reviewed, nothing sent.
func TestAnalyzeNeedsVision(t *testing.T) {
	ep := newReviewEndpoint(t)
	no := false
	cfg := ep.aiConfig()
	cfg.Vision = &no
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t)}
	r := analyzeRunner(t, client, cfg, RunOptions{Analyze: true})

	res := runFixture(t, r, welcomeFixture)[0]
	if !res.Passed || ep.calls.Load() != 0 {
		t.Fatalf("passed=%v calls=%d", res.Passed, ep.calls.Load())
	}
	if len(res.Analysis) != 1 || !strings.Contains(res.Analysis[0].Err, "see images") {
		t.Fatalf("analysis = %+v", res.Analysis)
	}
}

// No ai: block: nothing to send to, recorded, test unaffected.
func TestAnalyzeWithoutProviderSendsNothing(t *testing.T) {
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t)}
	r := analyzeRunner(t, client, config.AIConfig{}, RunOptions{Analyze: true})

	res := runFixture(t, r, welcomeFixture)[0]
	if !res.Passed || len(res.Analysis) != 1 || !strings.Contains(res.Analysis[0].Err, "not configured") {
		t.Fatalf("passed=%v analysis=%+v", res.Passed, res.Analysis)
	}
}

// A resolved environment value a model echoes in a finding is masked in the result.
func TestAnalyzeFindingsAreMaskedLikeOtherAIText(t *testing.T) {
	const secret = "quorvex-analyze-secret-value-longer-than-the-forty-character-cut"
	t.Setenv("PROBE_ANALYZE_SECRET", secret)
	ep := newReviewEndpoint(t)
	ep.reply = `{"findings":[{"category":"ui","text":"shows ` + secret + ` on screen"}]}`
	client := &fakeAIClient{screenshotPath: writeSolidPNGFixture(t)}
	r := analyzeRunner(t, client, ep.aiConfig(), RunOptions{Analyze: true})

	res := runFixture(t, r, "test \"t\"\n  see \"Token ${PROBE_ANALYZE_SECRET}\"\n")[0]
	if len(res.Analysis) != 1 || len(res.Analysis[0].Findings) != 1 {
		t.Fatalf("analysis = %+v", res.Analysis)
	}
	if got := res.Analysis[0].Findings[0].Text; strings.Contains(got, secret[:12]) {
		t.Fatalf("a resolved environment value reached the report text: %q", got)
	}
}
