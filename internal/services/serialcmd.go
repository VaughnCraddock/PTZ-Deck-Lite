// serialcmd.go — generic USB serial command device buttons.
// This is Sam Sabin's mic-stand integration: a button sends a text command
// (or raw hex) on press and another on release. The stand's Arduino sketch
// listens at 9600 baud for lines: FWD (raise), REV (lower), STOP. The motor
// runs until STOP — which is why a stand setup always needs a ■ Stop
// button, and why press = FWD / release = STOP is the safe pattern.
package services

import (
	"encoding/hex"
	"fmt"
	"strconv"
	"strings"

	"ptzdecklite/internal/models"
)

// Generic USB serial command device (mic stand / podium lift) — same
// behaviour as the Node edition's drivers/serialcmd.js.

func serialPayload(a *models.Action, phase string) []byte {
	text := a.SerialUp
	if phase == "down" {
		text = a.SerialDown
	}
	if text == "" {
		return nil
	}
	if a.SerialEncoding == "hex" {
		var clean strings.Builder
		for _, r := range text {
			if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') || (r >= 'A' && r <= 'F') {
				clean.WriteRune(r)
			}
		}
		if clean.Len() == 0 {
			return nil
		}
		raw, err := hex.DecodeString(clean.String())
		if err != nil {
			return nil
		}
		return raw
	}
	eol := "\n"
	switch a.SerialEol {
	case "crlf":
		eol = "\r\n"
	case "none":
		eol = ""
	}
	return []byte(text + eol)
}

func serialRunAction(dev models.SerialDevice, a *models.Action, phase string) ActionResult {
	if a == nil || a.Type != "serial-send" {
		return ActionResult{OK: true, Skipped: true}
	}
	buf := serialPayload(a, phase)
	if buf == nil {
		return ActionResult{OK: true, Skipped: true}
	}
	baud := dev.Baud
	if baud == 0 {
		baud = 9600
	}
	command := strconv.Quote(string(buf))
	if a.SerialEncoding == "hex" {
		command = "hex:" + hex.EncodeToString(buf)
	}
	when := "release"
	if phase == "down" {
		when = "press"
	}
	if err := serialWrite(dev.ComPort, baud, buf, true); err != nil {
		logf("[serial] Button %s command failed on %s @ %d baud: %s — %v", when, dev.ComPort, baud, command, err)
		return ActionResult{OK: false, Error: err.Error()}
	}
	logf("[serial] Button %s command sent on %s @ %d baud: %s", when, dev.ComPort, baud, command)
	return ActionResult{OK: true}
}

func serialDeviceStatus(dev models.SerialDevice) string {
	name := dev.Name
	if name == "" {
		name = "Serial device"
	}
	port := dev.ComPort
	if port == "" {
		port = "(no port set)"
	}
	baud := dev.Baud
	if baud == 0 {
		baud = 9600
	}
	return fmt.Sprintf("Serial device %q on %s @ %d baud.", name, port, baud)
}
