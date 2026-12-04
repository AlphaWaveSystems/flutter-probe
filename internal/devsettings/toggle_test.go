package devsettings

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestPlanReadAppearance(t *testing.T) {
	for _, tc := range []struct {
		name   string
		p      Platform
		device string
		want   string // "" when refused
	}{
		{"android", Android, "emulator-5554", "adb -s emulator-5554 shell cmd uimode night"},
		{"ios", IOS, "AAAAAAAA-0000-0000-0000-000000000000", "xcrun simctl ui AAAAAAAA-0000-0000-0000-000000000000 appearance"},
		{"booted is not a device", IOS, "booted", ""},
		{"no device", Android, "", ""},
		{"shell characters", Android, "emulator-5554; reboot", ""},
		{"unknown platform", "windows", "x1", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := PlanReadAppearance(tc.p, tc.device)
			if tc.want == "" {
				if err == nil {
					t.Fatalf("planned %v, want a refusal", c)
				}
				return
			}
			if err != nil || c.String() != tc.want {
				t.Errorf("command = %q, %v; want %q", c.String(), err, tc.want)
			}
		})
	}
}

func TestParseAppearance(t *testing.T) {
	for _, tc := range []struct {
		name string
		p    Platform
		out  string
		want string
		fail string // part of the error; "" when it parses
	}{
		{"android dark", Android, "Night mode: yes\n", "dark", ""},
		{"android light", Android, "Night mode: no\n", "light", ""},
		{"android auto has no state to flip", Android, "Night mode: auto\n", "", "set appearance"},
		{"android garbage", Android, "Error: unknown command", "", "could not read"},
		{"ios dark", IOS, "dark\n", "dark", ""},
		{"ios light", IOS, "light", "light", ""},
		{"ios unsupported", IOS, "unsupported\n", "", "could not read"},
		{"empty", IOS, "", "", "could not read"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ParseAppearance(tc.p, tc.out)
			if tc.fail != "" {
				if err == nil || !strings.Contains(err.Error(), tc.fail) {
					t.Fatalf("error = %v, want one containing %q", err, tc.fail)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Errorf("appearance = %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestOppositeAppearance(t *testing.T) {
	if OppositeAppearance("dark") != "light" || OppositeAppearance("light") != "dark" {
		t.Error("the opposite of dark is light and of light is dark")
	}
}

// The read of the airplane mode refuses every device PlanAirplaneMode refuses, so a toggle never reaches a device a set would not.
func TestPlanReadAirplaneMode(t *testing.T) {
	for _, tc := range []struct {
		name   string
		p      Platform
		device string
		want   string
	}{
		{"emulator", Android, "emulator-5554", "adb -s emulator-5554 shell settings get global airplane_mode_on"},
		{"physical usb device", Android, "R58M123ABC", ""},
		{"wireless debugging", Android, "adb-R58-x._adb-tls-connect._tcp", ""},
		{"network address", Android, "192.168.1.20:5555", ""},
		{"ios simulator", IOS, "AAAAAAAA-0000-0000-0000-000000000000", ""},
		{"booted", Android, "booted", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, err := PlanReadAirplaneMode(tc.p, tc.device)
			if tc.want == "" {
				if err == nil {
					t.Fatalf("planned %v, want a refusal", c)
				}
				return
			}
			if err != nil || c.String() != tc.want {
				t.Errorf("command = %q, %v; want %q", c.String(), err, tc.want)
			}
		})
	}
}

func TestParseAirplaneMode(t *testing.T) {
	for _, tc := range []struct {
		out  string
		want bool
		bad  bool
	}{
		{"1\n", true, false}, {"0\n", false, false}, {"null\n", false, false},
		{"", false, true}, {"Exception occurred", false, true}, {"2", false, true},
	} {
		got, err := ParseAirplaneMode(tc.out)
		if (err != nil) != tc.bad || got != tc.want {
			t.Errorf("ParseAirplaneMode(%q) = %v, %v; want %v, error %v", tc.out, got, err, tc.want, tc.bad)
		}
	}
}

type readFake struct {
	out []byte
	err error
	got []string
}

func (f *readFake) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.got = append(f.got, name+" "+strings.Join(args, " "))
	return f.out, f.err
}

func TestRead(t *testing.T) {
	c := Command{Name: "adb", Args: []string{"-s", "emulator-5554", "shell", "x"}}
	f := &readFake{out: []byte("1\n")}
	out, err := Read(context.Background(), f, c)
	if err != nil || out != "1\n" || len(f.got) != 1 || f.got[0] != c.String() {
		t.Errorf("Read = %q, %v, ran %v", out, err, f.got)
	}
	if _, err := Read(context.Background(), &readFake{out: []byte("offline"), err: errors.New("exit 1")}, c); err == nil {
		t.Error("a failed command must fail the read")
	}
	if _, err := Read(context.Background(), &readFake{out: []byte("java.lang.SecurityException: denied")}, c); err == nil {
		t.Error("adb exits 0 with an error text: the read must fail")
	}
}
