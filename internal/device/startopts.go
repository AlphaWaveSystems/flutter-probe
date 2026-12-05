package device

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"

	"github.com/alphawavesystems/flutter-probe/internal/locale"
)

// StartOptions says which device `probe device start` (and the MCP start_device) must give: the model, the OS
// version and the device language, and whether to replace a device of the same name. All fields are optional; with
// none set the old behaviour holds (start an existing AVD, or boot a simulator).
type StartOptions struct {
	Model       string // iOS: iPhone-11 (as in `xcrun simctl list devicetypes`); Android: pixel_6 (an avdmanager device id)
	OS          string // iOS: iOS-18-2 (also "iOS 18.2" or "18.2"); Android: android-34 (also "34")
	Locale      string // de_DE or de-DE: the language and region of the device itself
	ForceCreate bool   // replace the device of that name when it exists, instead of starting it
	Name        string // the name of the AVD or simulator to start or create; default derived from the model and OS
}

// Requested reports whether any of the options that choose or create a device is set.
func (o StartOptions) Requested() bool {
	return o.Model != "" || o.OS != "" || o.Locale != "" || o.ForceCreate
}

var (
	modelRE     = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	deviceNameE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
)

const (
	simTypePrefix    = "com.apple.CoreSimulator.SimDeviceType."
	simRuntimePrefix = "com.apple.CoreSimulator.SimRuntime."

	// DefaultAndroidModel is the avdmanager device used when --device-model is not given, as Maestro's start-device does.
	DefaultAndroidModel = "pixel_6"
)

// ValidateName checks a device name given by the caller: it becomes an AVD directory name or is passed to simctl.
func ValidateName(name string) error {
	if !deviceNameE.MatchString(name) {
		return fmt.Errorf("invalid device name %q: use letters, digits, '.', '_' and '-' (at most 64)", name)
	}
	return nil
}

// ParseDeviceLocale checks --device-locale. It takes de_DE and de-DE and returns the tag in both spellings. A bare
// language ("de") and the reset words are refused: a device language needs a region, as in Maestro.
func ParseDeviceLocale(s string) (locale.Tag, error) {
	t, err := locale.Parse(s)
	if err != nil {
		return locale.Tag{}, err
	}
	if t.System || !strings.Contains(t.BCP47, "-") {
		return locale.Tag{}, fmt.Errorf("invalid device locale %q: give a language and a region, such as de_DE or pt-BR", s)
	}
	return t, nil
}

// IOSDeviceTypeID maps iPhone-11 (or a full identifier) to com.apple.CoreSimulator.SimDeviceType.iPhone-11.
func IOSDeviceTypeID(model string) (string, error) {
	model = strings.TrimSpace(model)
	short := strings.TrimPrefix(model, simTypePrefix)
	if !modelRE.MatchString(short) {
		return "", fmt.Errorf("invalid device model %q: use a name such as iPhone-11 (see `xcrun simctl list devicetypes`)", model)
	}
	return simTypePrefix + short, nil
}

var iosVersionRE = regexp.MustCompile(`^(?:iOS[-_ ]?)?([0-9]+)(?:[-_.]([0-9]+))?$`)

// IOSRuntimeID maps iOS-18-2, "iOS 18.2", "18.2" or a full identifier to
// com.apple.CoreSimulator.SimRuntime.iOS-18-2.
func IOSRuntimeID(os string) (string, error) {
	os = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(os), simRuntimePrefix))
	m := iosVersionRE.FindStringSubmatch(os)
	if m == nil {
		return "", fmt.Errorf("invalid device OS %q: use a version such as iOS-18-2 or 18.2", os)
	}
	id := "iOS-" + m[1]
	if m[2] != "" {
		id += "-" + m[2]
	}
	return simRuntimePrefix + id, nil
}

// DefaultSimName is the name probe gives a simulator it creates from a model and an OS: probe-iPhone-11-iOS-18-2.
func DefaultSimName(typeID, runtimeID string) string {
	return "probe-" + strings.TrimPrefix(typeID, simTypePrefix) + "-" + strings.TrimPrefix(runtimeID, simRuntimePrefix)
}

var androidAPIRE = regexp.MustCompile(`^(?:android-)?([0-9]{1,3})$`)

// AndroidAPI maps android-34 or 34 to "34".
func AndroidAPI(os string) (string, error) {
	m := androidAPIRE.FindStringSubmatch(strings.TrimSpace(os))
	if m == nil {
		return "", fmt.Errorf("invalid device OS %q: use android-34 or 34", os)
	}
	return m[1], nil
}

// ValidateAndroidModel checks an avdmanager device id such as pixel_6.
func ValidateAndroidModel(model string) error {
	if !modelRE.MatchString(model) {
		return fmt.Errorf("invalid device model %q: use an avdmanager device id such as pixel_6 (see `avdmanager list device`)", model)
	}
	return nil
}

// DefaultAVDName is the name probe gives an AVD it creates: probe-pixel_6-android-34.
func DefaultAVDName(model, api string) string {
	return "probe-" + model + "-android-" + api
}

// SystemImage is an installed Android system image: system-images/<android-N>/<tag>/<abi>.
type SystemImage struct {
	API, Tag, ABI string
}

// Package is the sdkmanager package name of the image.
func (s SystemImage) Package() string {
	return "system-images;android-" + s.API + ";" + s.Tag + ";" + s.ABI
}

// HostABI is the system image ABI an emulator on this host can run.
func HostABI() string {
	if runtime.GOARCH == "arm64" {
		return "arm64-v8a"
	}
	return "x86_64"
}

// tagRank orders the image tags: google_apis first (it has the Play services a Flutter app usually wants without the
// locked-down Play Store image), then the plain AOSP image, then Play Store; anything else (TV, Wear, Automotive) last.
func tagRank(tag string) int {
	switch tag {
	case "google_apis":
		return 0
	case "default":
		return 1
	case "google_apis_playstore":
		return 2
	}
	return 3
}

// PickSystemImage chooses the system image for an AVD out of the installed ones: the host ABI only, the requested API
// (the highest installed one when api is empty), and the best tag. TV, Wear and Automotive images are never chosen
// for a phone.
func PickSystemImage(installed []SystemImage, api, abi string) (SystemImage, error) {
	var cands []SystemImage
	for _, s := range installed {
		if s.ABI == abi && tagRank(s.Tag) < 3 {
			cands = append(cands, s)
		}
	}
	if api != "" {
		var only []SystemImage
		for _, s := range cands {
			if s.API == api {
				only = append(only, s)
			}
		}
		if len(only) == 0 {
			return SystemImage{}, fmt.Errorf("no %s phone system image for android-%s is installed; install one with: sdkmanager \"system-images;android-%s;google_apis;%s\"", abi, api, api, abi)
		}
		cands = only
	}
	if len(cands) == 0 {
		return SystemImage{}, fmt.Errorf("no %s phone system image is installed; install one with: sdkmanager \"system-images;android-35;google_apis;%s\"", abi, abi)
	}
	sort.SliceStable(cands, func(i, j int) bool {
		ai, _ := strconv.Atoi(cands[i].API)
		aj, _ := strconv.Atoi(cands[j].API)
		if ai != aj {
			return ai > aj
		}
		return tagRank(cands[i].Tag) < tagRank(cands[j].Tag)
	})
	return cands[0], nil
}

// AndroidSDKRoot finds the Android SDK: ANDROID_HOME, ANDROID_SDK_ROOT, then the default install locations. "" when none.
func AndroidSDKRoot() string {
	cands := []string{os.Getenv("ANDROID_HOME"), os.Getenv("ANDROID_SDK_ROOT")}
	if home, err := os.UserHomeDir(); err == nil {
		cands = append(cands, filepath.Join(home, "Library", "Android", "sdk"), filepath.Join(home, "Android", "Sdk"))
	}
	for _, c := range cands {
		if c == "" {
			continue
		}
		if st, err := os.Stat(filepath.Join(c, "system-images")); err == nil && st.IsDir() {
			return c
		}
	}
	for _, c := range cands {
		if c != "" {
			if st, err := os.Stat(c); err == nil && st.IsDir() {
				return c
			}
		}
	}
	return ""
}

// InstalledSystemImages lists the system images under <sdk>/system-images.
func InstalledSystemImages(sdk string) []SystemImage {
	var out []SystemImage
	root := filepath.Join(sdk, "system-images")
	apis, _ := os.ReadDir(root)
	for _, a := range apis {
		api := strings.TrimPrefix(a.Name(), "android-")
		if api == a.Name() || !a.IsDir() {
			continue
		}
		tags, _ := os.ReadDir(filepath.Join(root, a.Name()))
		for _, t := range tags {
			abis, _ := os.ReadDir(filepath.Join(root, a.Name(), t.Name()))
			for _, b := range abis {
				if b.IsDir() {
					out = append(out, SystemImage{API: api, Tag: t.Name(), ABI: b.Name()})
				}
			}
		}
	}
	return out
}

// avdConfigFacts reads what an existing AVD was made from out of its config.ini text: the device id and the system
// image API. Either is "" when the file does not say.
func avdConfigFacts(config string) (model, api string) {
	for _, line := range strings.Split(config, "\n") {
		k, v, ok := strings.Cut(strings.TrimSpace(line), "=")
		if !ok {
			continue
		}
		switch strings.TrimSpace(k) {
		case "hw.device.name":
			model = strings.TrimSpace(v)
		case "image.sysdir.1":
			// system-images/android-35/google_apis/arm64-v8a/
			for _, part := range strings.Split(strings.TrimSpace(v), "/") {
				if strings.HasPrefix(part, "android-") {
					api = strings.TrimPrefix(part, "android-")
				}
			}
		}
	}
	return model, api
}

// ExistingAVDMismatch says why an AVD that already exists is not the device that was asked for ("" when it is, or
// when the request names no model or OS). model and api are what was requested ("" for not given).
func ExistingAVDMismatch(config, model, api string) string {
	gotModel, gotAPI := avdConfigFacts(config)
	if model != "" && gotModel != "" && gotModel != model {
		return fmt.Sprintf("it is model %s, not %s", gotModel, model)
	}
	if api != "" && gotAPI != "" && gotAPI != api {
		return fmt.Sprintf("it is android-%s, not android-%s", gotAPI, api)
	}
	return ""
}
