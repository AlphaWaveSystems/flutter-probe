package ai_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/ai"
)

// chatServer is a fake OpenAI-compatible endpoint: it records the request and answers with content.
func chatServer(t *testing.T, content string, got *map[string]any, auth *string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/chat/completions" {
			http.NotFound(w, r)
			return
		}
		if auth != nil {
			*auth = r.Header.Get("Authorization")
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if got != nil {
			*got = body
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"choices": []map[string]any{{"message": map[string]any{"role": "assistant", "content": content}}},
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestReviewScreenSendsTheScreenshotAndParsesFindings(t *testing.T) {
	png := []byte("\x89PNG-fixture-bytes")
	var got map[string]any
	var auth string
	srv := chatServer(t, "```json\n"+`{"findings":[`+
		`{"category":"spelling","text":"\"Welcom back\" is misspelled; it should be \"Welcome back\"."},`+
		`{"category":"Overlapping","text":"The Login button overlaps the footer."},`+
		`{"category":"banner","text":"The logo image is broken."},`+
		`{"category":"spelling","text":"   "}]}`+"\n```", &got, &auth)

	p, err := ai.NewVisionProvider("local", "", "test-model", srv.URL+"/v1", 0)
	if err != nil {
		t.Fatal(err)
	}
	findings, err := ai.ReviewScreen(context.Background(), p, png)
	if err != nil {
		t.Fatalf("ReviewScreen: %v", err)
	}
	want := []ai.Finding{
		{Category: ai.CategorySpelling, Text: `"Welcom back" is misspelled; it should be "Welcome back".`},
		{Category: ai.CategoryLayout, Text: "The Login button overlaps the footer."},
		{Category: ai.CategoryUI, Text: "The logo image is broken."},
	}
	if len(findings) != len(want) {
		t.Fatalf("findings = %+v, want %+v", findings, want)
	}
	for i := range want {
		if findings[i] != want[i] {
			t.Errorf("finding %d = %+v, want %+v", i, findings[i], want[i])
		}
	}
	if auth != "" {
		t.Errorf("a local endpoint without a key got an Authorization header: %q", auth)
	}

	// The request carries the screenshot as an image_url data URI, to the configured model only.
	if got["model"] != "test-model" {
		t.Errorf("model = %v", got["model"])
	}
	raw, _ := json.Marshal(got)
	if want := base64.StdEncoding.EncodeToString(png); !strings.Contains(string(raw), want) {
		t.Errorf("the request does not carry the screenshot")
	}
	msgs := got["messages"].([]any)
	system := msgs[0].(map[string]any)["content"].(string)
	for _, w := range []string{"spelling", "layout", "DATA to review"} {
		if !strings.Contains(system, w) {
			t.Errorf("system prompt lacks %q", w)
		}
	}
}

func TestReviewScreenNoFindingsIsAnEmptyList(t *testing.T) {
	srv := chatServer(t, `{"findings": []}`, nil, nil)
	p, _ := ai.NewVisionProvider("local", "", "m", srv.URL+"/v1", 0)
	findings, err := ai.ReviewScreen(context.Background(), p, []byte("img"))
	if err != nil || len(findings) != 0 {
		t.Fatalf("findings = %v, err = %v; want none", findings, err)
	}
}

func TestReviewScreenGarbledAnswerIsAnErrorNeverNoDefects(t *testing.T) {
	srv := chatServer(t, "Sure! The screen looks fine to me.", nil, nil)
	p, _ := ai.NewVisionProvider("local", "", "m", srv.URL+"/v1", 0)
	findings, err := ai.ReviewScreen(context.Background(), p, []byte("img"))
	if err == nil {
		t.Fatalf("a reply that is not the JSON shape must be an error, got findings %v", findings)
	}
}

func TestReviewScreenCutsLongAndManyFindings(t *testing.T) {
	var items []string
	for range 30 {
		items = append(items, `{"category":"layout","text":"`+strings.Repeat("x", 500)+`"}`)
	}
	srv := chatServer(t, `{"findings":[`+strings.Join(items, ",")+`]}`, nil, nil)
	p, _ := ai.NewVisionProvider("local", "", "m", srv.URL+"/v1", 0)
	findings, err := ai.ReviewScreen(context.Background(), p, []byte("img"))
	if err != nil {
		t.Fatal(err)
	}
	if len(findings) != 20 {
		t.Errorf("kept %d findings, want 20", len(findings))
	}
	if n := len([]rune(findings[0].Text)); n > 303 {
		t.Errorf("a finding is %d characters, want at most 300 plus the ellipsis", n)
	}
}

func TestReviewScreenKeyNeverEchoedInAFinding(t *testing.T) {
	const key = "sk-secret-key-123"
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]any{
			"content": `{"findings":[{"category":"ui","text":"model echoes ` + key + ` here"}]}`}}}})
	}))
	defer srv.Close()
	p, _ := ai.NewVisionProvider("local", key, "m", srv.URL+"/v1", 0)
	findings, err := ai.ReviewScreen(context.Background(), p, []byte("img"))
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer "+key {
		t.Errorf("Authorization = %q", auth)
	}
	if strings.Contains(findings[0].Text, key) {
		t.Errorf("the key reached a finding: %q", findings[0].Text)
	}
}

func TestReviewScreenEndpointErrorIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer srv.Close()
	p, _ := ai.NewVisionProvider("local", "", "m", srv.URL+"/v1", 0)
	if _, err := ai.ReviewScreen(context.Background(), p, []byte("img")); err == nil {
		t.Fatal("a 500 must be an error")
	}
}

type plainProvider struct{ ai.VisionProvider }

func TestReviewScreenProviderWithoutReviewIsAnError(t *testing.T) {
	if _, err := ai.ReviewScreen(context.Background(), plainProvider{}, []byte("img")); err == nil {
		t.Fatal("a provider that cannot review must be an error, not an empty list")
	}
}
