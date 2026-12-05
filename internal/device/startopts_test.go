package device

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIOSDeviceTypeAndRuntimeIDs(t *testing.T) {
	typeCases := []struct{ in, want, err string }{
		{"iPhone-11", "com.apple.CoreSimulator.SimDeviceType.iPhone-11", ""},
		{"com.apple.CoreSimulator.SimDeviceType.iPhone-17-Pro", "com.apple.CoreSimulator.SimDeviceType.iPhone-17-Pro", ""},
		{" iPhone-17-Pro ", "com.apple.CoreSimulator.SimDeviceType.iPhone-17-Pro", ""},
		{"iPhone 11", "", "invalid device model"},
		{"../x", "", "invalid device model"},
		{"", "", "invalid device model"},
	}
	for _, tc := range typeCases {
		got, err := IOSDeviceTypeID(tc.in)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("IOSDeviceTypeID(%q) err = %v, want %q", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("IOSDeviceTypeID(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	rtCases := []struct{ in, want, err string }{
		{"iOS-18-2", "com.apple.CoreSimulator.SimRuntime.iOS-18-2", ""},
		{"iOS 18.2", "com.apple.CoreSimulator.SimRuntime.iOS-18-2", ""},
		{"18.2", "com.apple.CoreSimulator.SimRuntime.iOS-18-2", ""},
		{"iOS-26", "com.apple.CoreSimulator.SimRuntime.iOS-26", ""},
		{"com.apple.CoreSimulator.SimRuntime.iOS-26-5", "com.apple.CoreSimulator.SimRuntime.iOS-26-5", ""},
		{"android-34", "", "invalid device OS"},
		{"iOS-x", "", "invalid device OS"},
	}
	for _, tc := range rtCases {
		got, err := IOSRuntimeID(tc.in)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("IOSRuntimeID(%q) err = %v, want %q", tc.in, err, tc.err)
			}
			continue
		}
		if err != nil || got != tc.want {
			t.Errorf("IOSRuntimeID(%q) = %q, %v; want %q", tc.in, got, err, tc.want)
		}
	}
	if got := DefaultSimName("com.apple.CoreSimulator.SimDeviceType.iPhone-11", "com.apple.CoreSimulator.SimRuntime.iOS-18-2"); got != "probe-iPhone-11-iOS-18-2" {
		t.Errorf("DefaultSimName = %q", got)
	}
}

func TestAndroidAPIAndModel(t *testing.T) {
	for in, want := range map[string]string{"android-34": "34", "34": "34", " android-35 ": "35"} {
		if got, err := AndroidAPI(in); err != nil || got != want {
			t.Errorf("AndroidAPI(%q) = %q, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "iOS-18", "android-", "android-3x", "android-1234"} {
		if _, err := AndroidAPI(bad); err == nil {
			t.Errorf("AndroidAPI(%q) accepted", bad)
		}
	}
	if err := ValidateAndroidModel("pixel_6"); err != nil {
		t.Error(err)
	}
	for _, bad := range []string{"", "pixel 6", "-d", "a;b", "pixel/6"} {
		if ValidateAndroidModel(bad) == nil {
			t.Errorf("ValidateAndroidModel(%q) accepted", bad)
		}
	}
	if got := DefaultAVDName("pixel_6", "35"); got != "probe-pixel_6-android-35" {
		t.Errorf("DefaultAVDName = %q", got)
	}
	if ValidateName("my avd") == nil || ValidateName("-x") == nil || ValidateName("probe-1.a_b") != nil {
		t.Error("ValidateName wrong")
	}
}

func TestParseDeviceLocale(t *testing.T) {
	for in, want := range map[string][2]string{"de_DE": {"de-DE", "de_DE"}, "pt-br": {"pt-BR", "pt_BR"}, "zh_Hans_CN": {"zh-Hans-CN", "zh_Hans_CN"}} {
		got, err := ParseDeviceLocale(in)
		if err != nil || got.BCP47 != want[0] || got.POSIX != want[1] {
			t.Errorf("ParseDeviceLocale(%q) = %+v, %v", in, got, err)
		}
	}
	for _, bad := range []string{"", "de", "system", "default", "d", "de_", "de-DE-x$"} {
		if _, err := ParseDeviceLocale(bad); err == nil {
			t.Errorf("ParseDeviceLocale(%q) accepted", bad)
		}
	}
}

func TestPickSystemImage(t *testing.T) {
	installed := []SystemImage{
		{"34", "android-tv", "arm64-v8a"},
		{"35", "google_apis_playstore", "arm64-v8a"},
		{"35", "google_apis", "arm64-v8a"},
		{"34", "google_apis", "arm64-v8a"},
		{"36", "google_apis", "x86_64"},
		{"33", "wear", "arm64-v8a"},
	}
	cases := []struct {
		api, abi string
		want     string
		err      string
	}{
		{"", "arm64-v8a", "system-images;android-35;google_apis;arm64-v8a", ""},
		{"34", "arm64-v8a", "system-images;android-34;google_apis;arm64-v8a", ""},
		{"33", "arm64-v8a", "", "sdkmanager \"system-images;android-33;google_apis;arm64-v8a\""},
		{"36", "arm64-v8a", "", "no arm64-v8a phone system image for android-36"},
		{"", "x86", "", "no x86 phone system image is installed"},
		{"", "x86_64", "system-images;android-36;google_apis;x86_64", ""},
	}
	for _, tc := range cases {
		got, err := PickSystemImage(installed, tc.api, tc.abi)
		if tc.err != "" {
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("api %q abi %q: err = %v, want %q", tc.api, tc.abi, err, tc.err)
			}
			continue
		}
		if err != nil || got.Package() != tc.want {
			t.Errorf("api %q abi %q: %q, %v; want %q", tc.api, tc.abi, got.Package(), err, tc.want)
		}
	}
	// A tag tie at the same API: google_apis beats the plain image, which beats Play Store.
	got, _ := PickSystemImage([]SystemImage{{"35", "google_apis_playstore", "x86_64"}, {"35", "default", "x86_64"}, {"35", "google_apis", "x86_64"}}, "35", "x86_64")
	if got.Tag != "google_apis" {
		t.Errorf("tag preference: %+v", got)
	}
}

func TestInstalledSystemImages(t *testing.T) {
	sdk := t.TempDir()
	for _, p := range []string{"android-35/google_apis/arm64-v8a", "android-34/android-tv/arm64-v8a", "extras/x/y"} {
		if err := os.MkdirAll(filepath.Join(sdk, "system-images", p), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// A stray file at each level is ignored.
	_ = os.WriteFile(filepath.Join(sdk, "system-images", "android-35", "note.txt"), nil, 0o644)
	got := InstalledSystemImages(sdk)
	if len(got) != 2 {
		t.Fatalf("got %+v", got)
	}
	pkgs := got[0].Package() + " " + got[1].Package()
	if !strings.Contains(pkgs, "system-images;android-35;google_apis;arm64-v8a") || !strings.Contains(pkgs, "android-34;android-tv") {
		t.Errorf("packages: %s", pkgs)
	}
	if InstalledSystemImages(filepath.Join(sdk, "missing")) != nil {
		t.Error("a missing SDK must give none")
	}
}

func TestExistingAVDMismatch(t *testing.T) {
	cfg := "hw.device.name=pixel_6\nimage.sysdir.1=system-images/android-35/google_apis/arm64-v8a/\n"
	cases := []struct{ model, api, want string }{
		{"", "", ""},
		{"pixel_6", "35", ""},
		{"pixel_7", "", "it is model pixel_6, not pixel_7"},
		{"", "34", "it is android-35, not android-34"},
	}
	for _, tc := range cases {
		if got := ExistingAVDMismatch(cfg, tc.model, tc.api); got != tc.want {
			t.Errorf("(%q,%q) = %q, want %q", tc.model, tc.api, got, tc.want)
		}
	}
	if got := ExistingAVDMismatch("", "pixel_7", "34"); got != "" {
		t.Errorf("an unreadable config must not block a start: %q", got)
	}
}

func TestStartOptionsRequested(t *testing.T) {
	if (StartOptions{}).Requested() || (StartOptions{Name: "x"}).Requested() {
		t.Error("no option chosen must not be a request")
	}
	for _, o := range []StartOptions{{Model: "m"}, {OS: "1"}, {Locale: "de_DE"}, {ForceCreate: true}} {
		if !o.Requested() {
			t.Errorf("%+v not requested", o)
		}
	}
}
