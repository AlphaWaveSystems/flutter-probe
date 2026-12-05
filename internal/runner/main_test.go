package runner

import (
	"context"
	"errors"
	"os"
	"testing"
)

// The unit tests never run the host's xcrun or adb: a test that wants a device screen replaces deviceScreenPNG itself (fakeDeviceShot). Without this, a test
// whose fake device context names a platform would run a real capture on whatever device the machine has attached (FP-278).
func TestMain(m *testing.M) {
	deviceScreenPNG = func(context.Context, *DeviceContext) ([]byte, error) {
		return nil, errors.New("no device in a unit test")
	}
	os.Exit(m.Run())
}
