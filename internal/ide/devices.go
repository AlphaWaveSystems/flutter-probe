package ide

import (
	"context"
	"encoding/json"
	"time"

	"github.com/alphawavesystems/flutter-probe/internal/device"
)

// listTimeout bounds one list_devices call. The transport answers one request at a time, so a listing that hangs would hold every
// request behind it; the limit keeps an editor from waiting for good.
const listTimeout = 60 * time.Second

// listDevicesFn lists the devices. It is a variable so the tests can answer without adb or simctl.
var listDevicesFn = func(ctx context.Context) ([]device.Device, error) {
	return device.NewManager().List(ctx)
}

// deviceOut is one device in the answer. The fields come from adb and simctl output, so each one is cleaned to a single line.
type deviceOut struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Platform  string `json:"platform"`
	State     string `json:"state"`
	OSVersion string `json:"os_version,omitempty"`
	Transport string `json:"transport,omitempty"`
	Model     string `json:"model,omitempty"`
}

// listDevices answers list_devices with the same listing probe device list prints, and it takes no parameters.
func listDevices(_ json.RawMessage) (any, *rpcError) {
	ctx, cancel := context.WithTimeout(context.Background(), listTimeout)
	defer cancel()
	devs, err := listDevicesFn(ctx)
	if err != nil {
		return nil, &rpcError{codeInternal, "listing devices: " + device.CleanOneLine(err.Error(), 200)}
	}
	out := make([]deviceOut, 0, len(devs))
	for _, d := range devs {
		out = append(out, deviceOut{
			ID:        device.CleanOneLine(d.ID, 80),
			Name:      device.CleanOneLine(d.Name, 80),
			Platform:  string(d.Platform),
			State:     device.CleanOneLine(d.State, 40),
			OSVersion: device.CleanOneLine(d.OSVersion, 40),
			Transport: device.CleanOneLine(d.Transport, 40),
			Model:     device.CleanOneLine(d.Model, 80),
		})
	}
	return map[string]any{"devices": out}, nil
}
