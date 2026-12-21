package services

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"ptzdecklite/internal/models"
)

type serialDeviceTestResult struct {
	OK        bool   `json:"ok"`
	Cancelled bool   `json:"cancelled,omitempty"`
	Message   string `json:"message"`
	Error     string `json:"error,omitempty"`
}

// testSerialDevice verifies that the selected port is enumerated and accepts
// the controller's safe STOP command. The Arduino protocol is one way, so a
// successful write cannot prove that the firmware received or acknowledged it.
func testSerialDevice(ctx context.Context, device models.SerialDevice) serialDeviceTestResult {
	port := strings.TrimSpace(device.ComPort)
	if port == "" {
		return serialDeviceTestResult{Error: "Choose a serial port first."}
	}
	baud := device.Baud
	if baud <= 0 {
		return serialDeviceTestResult{Error: "Enter a positive baud rate."}
	}
	found := false
	for _, info := range listSerialPorts() {
		if serialPortKey(info.Path) == serialPortKey(port) {
			found = true
			break
		}
	}
	if !found {
		return serialDeviceTestResult{Error: fmt.Sprintf("%s is not listed on this computer. Check the USB cable and Arduino driver.", port)}
	}
	if err := serialManager.writeContext(ctx, port, baud, []byte("STOP\n"), true); err != nil {
		if errors.Is(err, context.Canceled) {
			return serialDeviceTestResult{Cancelled: true, Error: "Test cancelled before STOP was sent."}
		}
		return serialDeviceTestResult{Error: fmt.Sprintf("%s was found, but the serial test failed: %v", port, err)}
	}
	return serialDeviceTestResult{OK: true, Message: fmt.Sprintf("Driver and serial write OK on %s at %d baud. Sent STOP; this Arduino protocol has no reply, so board acknowledgement cannot be verified.", port, baud)}
}
