package cloud

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These tests hold the requests our farm providers send to the ones the vendors' pages describe. They are not a test against a live account.

// vendorCall is one request as the vendor would receive it.
type vendorCall struct {
	Method, Host, Path, Query string
	Form                      map[string]string // multipart fields; a file's value is "file:<name>"
	Body                      string
}

// toServer sends every request to srv and keeps the host the provider asked for.
type toServer struct{ srv *url.URL }

func (t toServer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("X-Vendor-Host", r.URL.Host)
	r.URL.Scheme, r.URL.Host = t.srv.Scheme, t.srv.Host
	return http.DefaultTransport.RoundTrip(r)
}

// fakeVendor answers every request with status and body, and records what was asked.
func fakeVendor(t *testing.T, status int, body string) (*http.Client, *[]vendorCall) {
	t.Helper()
	calls := &[]vendorCall{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c := vendorCall{Method: r.Method, Host: r.Header.Get("X-Vendor-Host"), Path: r.URL.Path, Query: r.URL.RawQuery}
		if user, pass, ok := r.BasicAuth(); !ok || user != "u" || pass != "k" {
			t.Errorf("%s %s: basic auth = %q %q %v", r.Method, r.URL.Path, user, pass, ok)
		}
		if strings.HasPrefix(r.Header.Get("Content-Type"), "multipart/form-data") {
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Errorf("multipart form: %v", err)
			} else {
				c.Form = map[string]string{}
				for k, v := range r.MultipartForm.Value {
					c.Form[k] = v[0]
				}
				for k, f := range r.MultipartForm.File {
					c.Form[k] = "file:" + f[0].Filename
				}
			}
		} else {
			b, _ := io.ReadAll(r.Body)
			c.Body = string(b)
		}
		*calls = append(*calls, c)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	return &http.Client{Transport: toServer{u}}, calls
}

func appFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "app-release.apk")
	if err := os.WriteFile(p, []byte("apk"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func onlyCall(t *testing.T, calls *[]vendorCall) vendorCall {
	t.Helper()
	if len(*calls) != 1 {
		t.Fatalf("sent %d requests, want 1: %+v", len(*calls), *calls)
	}
	return (*calls)[0]
}

func TestBrowserStackStopSendsOnlyTheWebDriverDelete(t *testing.T) {
	for _, tc := range []struct {
		name    string
		status  int
		wantErr string
	}{
		{"ended", 200, ""},
		{"already ended by the farm", 404, ""},
		{"refused", 401, "HTTP 401"},
		{"farm error", 500, "HTTP 500"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			client, calls := fakeVendor(t, tc.status, `{"value":null}`)
			p := &browserStack{username: "u", accessKey: "k", http: client}
			err := p.StopSession(context.Background(), Session{ID: "s1"})
			if tc.wantErr == "" && err != nil {
				t.Errorf("error = %v, want none", err)
			}
			if tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)) {
				t.Errorf("error = %v, want %q: a session that was not stopped keeps a device busy", err, tc.wantErr)
			}
			c := onlyCall(t, calls)
			if c.Method != http.MethodDelete || c.Host != "hub-cloud.browserstack.com" || c.Path != "/wd/hub/session/s1" {
				t.Errorf("request = %+v, want the DELETE of the session on the hub", c)
			}
		})
	}
}

func TestSauceLabsUploadSendsTheFileName(t *testing.T) {
	client, calls := fakeVendor(t, 201, `{"item":{"id":"abc"}}`)
	p := &sauceLabs{username: "u", accessKey: "k", region: "us-west-1", http: client}
	id, err := p.UploadApp(context.Background(), appFile(t))
	if err != nil {
		t.Fatal(err)
	}
	if id != "storage:abc" {
		t.Errorf("app id = %q, want storage:<file id>", id)
	}
	c := onlyCall(t, calls)
	if c.Method != http.MethodPost || c.Path != "/v1/storage/upload" || c.Form["payload"] != "file:app-release.apk" || c.Form["name"] != "app-release.apk" {
		t.Errorf("request = %+v, want the payload and its name", c)
	}
}

func TestLambdaTestRequestsMatchTheVendorReference(t *testing.T) {
	t.Run("upload", func(t *testing.T) {
		client, calls := fakeVendor(t, 200, `{"app_url":"lt://APP1"}`)
		p := &lambdaTest{username: "u", accessKey: "k", region: "us", http: client}
		id, err := p.UploadApp(context.Background(), appFile(t))
		if err != nil || id != "lt://APP1" {
			t.Fatalf("upload = %q, %v", id, err)
		}
		c := onlyCall(t, calls)
		if c.Method != http.MethodPost || c.Host != "manual-api.lambdatest.com" || c.Path != "/app/upload/realDevice" || c.Form["appFile"] != "file:app-release.apk" || c.Form["name"] != "app-release.apk" {
			t.Errorf("request = %+v", c)
		}
	})

	t.Run("devices", func(t *testing.T) {
		client, calls := fakeVendor(t, 200, `[{"deviceName":"iPhone 15","platformName":"iOS","platformVersion":"17"},{"deviceName":"Pixel 8","platformName":"Android","platformVersion":"14"}]`)
		p := &lambdaTest{username: "u", accessKey: "k", region: "eu", http: client}
		got, err := p.ListDevices(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 2 || got[0].OS != "ios" || got[0].Name != "iPhone 15" || got[0].Version != "17" || got[1].OS != "android" {
			t.Errorf("devices = %+v", got)
		}
		c := onlyCall(t, calls)
		if c.Method != http.MethodGet || c.Host != "mobile-api.lambdatest.com" || c.Path != "/mobile-automation/api/v1/list" || c.Query != "region=eu" {
			t.Errorf("request = %+v", c)
		}
	})

	t.Run("session", func(t *testing.T) {
		client, calls := fakeVendor(t, 200, `{"value":{"sessionId":"s1"}}`)
		p := &lambdaTest{username: "u", accessKey: "k", region: "us", http: client}
		s, err := p.StartSession(context.Background(), "lt://APP1", "Pixel 8-14")
		if err != nil || s.ID != "s1" {
			t.Fatalf("session = %+v, %v", s, err)
		}
		c := onlyCall(t, calls)
		if c.Host != "mobile-hub.lambdatest.com" || c.Path != "/wd/hub/session" {
			t.Errorf("request = %+v", c)
		}
		var sent struct {
			Capabilities struct {
				AlwaysMatch struct {
					PlatformName string         `json:"platformName"`
					LT           map[string]any `json:"lt:options"`
				} `json:"alwaysMatch"`
			} `json:"capabilities"`
		}
		if err := json.Unmarshal([]byte(c.Body), &sent); err != nil {
			t.Fatal(err)
		}
		lt := sent.Capabilities.AlwaysMatch.LT
		name, version := ParseDeviceString("Pixel 8-14")
		want := map[string]any{"app": "lt://APP1", "deviceName": name, "platformVersion": version, "platformName": sent.Capabilities.AlwaysMatch.PlatformName, "isRealMobile": true, "w3c": true}
		for k, v := range want {
			if lt[k] != v {
				t.Errorf("lt:options %s = %v, want %v", k, lt[k], v)
			}
		}
	})

	t.Run("video", func(t *testing.T) {
		client, calls := fakeVendor(t, 200, `{"status":"success","url":"https://v/1.mp4","view_video_url":"https://v/view"}`)
		p := &lambdaTest{username: "u", accessKey: "k", region: "us", http: client}
		a, err := p.GetSessionArtifacts(context.Background(), "s1")
		if err != nil || a.VideoURL != "https://v/1.mp4" {
			t.Fatalf("artifacts = %+v, %v", a, err)
		}
		c := onlyCall(t, calls)
		if c.Method != http.MethodGet || c.Host != "mobile-api.lambdatest.com" || c.Path != "/mobile-automation/api/v1/sessions/s1/video" {
			t.Errorf("request = %+v", c)
		}
	})

	t.Run("region", func(t *testing.T) {
		for in, want := range map[string]string{"": "us", "eu": "eu"} {
			p, err := newLambdaTest(map[string]string{"username": "u", "access_key": "k", "region": in})
			if err != nil || p.region != want {
				t.Errorf("region %q = %q, %v; want %q", in, p.region, err, want)
			}
		}
	})
}
