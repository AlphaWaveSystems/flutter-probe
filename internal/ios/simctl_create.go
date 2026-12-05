package ios

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// Delete removes a simulator. The simulator must be shut down.
func (s *SimCtl) Delete(ctx context.Context, udid string) error {
	if !ValidSimulatorUDID(udid) {
		return fmt.Errorf("simctl delete: %q is not a simulator UDID", udid)
	}
	if _, err := s.run(ctx, "delete", udid); err != nil {
		return fmt.Errorf("simctl delete: %w", err)
	}
	return nil
}

// DeviceTypeIDs lists the identifiers of the device types this Xcode can create, such as
// com.apple.CoreSimulator.SimDeviceType.iPhone-11.
func (s *SimCtl) DeviceTypeIDs(ctx context.Context) ([]string, error) {
	out, err := s.run(ctx, "list", "devicetypes", "--json")
	if err != nil {
		return nil, err
	}
	var v struct {
		DeviceTypes []struct {
			Identifier string `json:"identifier"`
		} `json:"devicetypes"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("simctl parse: %w", err)
	}
	ids := make([]string, 0, len(v.DeviceTypes))
	for _, d := range v.DeviceTypes {
		ids = append(ids, d.Identifier)
	}
	return ids, nil
}

// RuntimeIDs lists the identifiers of the installed, available iOS runtimes, such as
// com.apple.CoreSimulator.SimRuntime.iOS-18-2.
func (s *SimCtl) RuntimeIDs(ctx context.Context) ([]string, error) {
	out, err := s.run(ctx, "list", "runtimes", "--json")
	if err != nil {
		return nil, err
	}
	var v struct {
		Runtimes []struct {
			Identifier  string `json:"identifier"`
			IsAvailable bool   `json:"isAvailable"`
		} `json:"runtimes"`
	}
	if err := json.Unmarshal(out, &v); err != nil {
		return nil, fmt.Errorf("simctl parse: %w", err)
	}
	var ids []string
	for _, r := range v.Runtimes {
		if r.IsAvailable && strings.Contains(r.Identifier, ".iOS-") {
			ids = append(ids, r.Identifier)
		}
	}
	return ids, nil
}

// SetLanguageShutdown writes the device language and region into the global preferences of a SHUT DOWN simulator, so
// the next boot comes up in it. bcp47 is the language tag (de-DE) and posix the region (de_DE). A booted simulator
// keeps what it loaded, which is why the caller refuses to do this to one.
func (s *SimCtl) SetLanguageShutdown(ctx context.Context, udid, bcp47, posix string) error {
	data := s.simDataPath(udid)
	if data == "" {
		return fmt.Errorf("set language: %q is not a simulator UDID", udid)
	}
	// plutil edits the file itself. `defaults write <path>` goes through the host's preferences daemon, which
	// flushes later and so raced the simulator's first boot (it came up in another language).
	plist := data + "/Library/Preferences/.GlobalPreferences.plist"
	// Never the Mac's own preferences: a write there changed a developer's laptop language. The file must sit inside this
	// simulator's own data folder, whatever the UDID or the home folder looked like.
	if !withinDir(plist, data) || !strings.Contains(plist, "/Library/Developer/CoreSimulator/Devices/") {
		return fmt.Errorf("set language: refusing to write %q, it is not inside the simulator's own data folder", plist)
	}
	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return fmt.Errorf("set language: %w", err)
	}
	if _, err := os.Stat(plist); err != nil {
		if out, err := exec.CommandContext(ctx, "plutil", "-create", "binary1", plist).CombinedOutput(); err != nil {
			return fmt.Errorf("set language: plutil -create: %s: %w", strings.TrimSpace(string(out)), err)
		}
	}
	langs, _ := json.Marshal([]string{bcp47})
	for _, args := range [][]string{
		{"-replace", "AppleLanguages", "-json", string(langs), plist},
		{"-replace", "AppleLocale", "-string", posix, plist},
	} {
		if out, err := exec.CommandContext(ctx, "plutil", args...).CombinedOutput(); err != nil {
			return fmt.Errorf("set language: plutil %s: %s: %w", args[1], strings.TrimSpace(string(out)), err)
		}
	}
	return nil
}

// withinDir reports whether path is dir or lies under it once both are cleaned, so ".." cannot climb out.
func withinDir(path, dir string) bool {
	p, d := filepath.Clean(path), filepath.Clean(dir)
	return p == d || strings.HasPrefix(p, d+string(filepath.Separator))
}
