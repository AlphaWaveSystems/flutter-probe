package ide

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// bidiOverride is U+202E, a right-to-left override that can make a name read backwards in a list. It is built from its code point
// so that the source holds no invisible character.
var bidiOverride = string(rune(0x202e))

func TestListDevicesCleansEveryField(t *testing.T) {
	useDevices(t, []device.Device{{
		ID:        "ABC\n123",
		Name:      "Pixel" + bidiOverride + " 7\nDROP",
		Platform:  device.PlatformAndroid,
		State:     "online\r",
		OSVersion: "Android 14",
	}}, nil)
	res, rpcErr := listDevices(nil)
	if rpcErr != nil {
		t.Fatalf("list_devices refused: %d %s", rpcErr.Code, rpcErr.Message)
	}
	b, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Devices []deviceOut `json:"devices"`
	}
	if err := json.Unmarshal(b, &out); err != nil || len(out.Devices) != 1 {
		t.Fatalf("answer %s: want one device", b)
	}
	d := out.Devices[0]
	for _, field := range []string{d.ID, d.Name, d.State, d.OSVersion} {
		if strings.ContainsAny(field, "\n\r"+bidiOverride) {
			t.Errorf("field %q holds a line break or a bidi control: the editor shows it as text on one line", field)
		}
	}
	if d.Platform != "android" {
		t.Errorf("platform %q, want android", d.Platform)
	}
}

func TestListDevicesAnswersAnEmptyList(t *testing.T) {
	useDevices(t, nil, nil)
	res, rpcErr := listDevices(nil)
	if rpcErr != nil {
		t.Fatalf("list_devices refused: %d %s", rpcErr.Code, rpcErr.Message)
	}
	b, _ := json.Marshal(res)
	if string(b) != `{"devices":[]}` {
		t.Fatalf("answer %s, want an empty list, not null", b)
	}
}

func TestListDevicesFailureIsOneLine(t *testing.T) {
	useDevices(t, nil, errors.New("adb: no devices\nsecond line"))
	_, rpcErr := listDevices(nil)
	if rpcErr == nil || rpcErr.Code != codeInternal || strings.Contains(rpcErr.Message, "\n") {
		t.Fatalf("got %+v: want an internal error on one line", rpcErr)
	}
}
