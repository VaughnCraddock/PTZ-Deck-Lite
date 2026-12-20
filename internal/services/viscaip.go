// viscaip.go — the VISCA-over-IP driver: the exact same VISCA packets as
// the serial driver (visca.go), sent over the network instead of a COM
// port. Cameras like the ADKIDO 20X (and other generic VISCA-over-IP
// models) listen for raw VISCA packets on UDP port 52381 — the standard
// VISCA-over-IP port. Fire-and-forget like serial: these cameras do not
// send replies for movement/preset commands, so a sent packet is success.
package services

import (
	"encoding/hex"
	"fmt"
	"net"
	"strings"
	"time"

	"ptzdecklite/internal/models"
)

type viscaIPDriver struct{}

const defaultViscaIPPort = 52381

func (viscaIPDriver) runAction(cam models.Camera, a *models.Action, phase string, ctx *actionCtx) ActionResult {
	pkt := viscaPacket(cam, a, phase)
	if pkt == nil {
		return ActionResult{OK: true, Skipped: true}
	}
	q := "VISCA-IP " + strings.ToUpper(hex.EncodeToString(pkt))
	if strings.TrimSpace(cam.IP) == "" {
		return ActionResult{OK: false, Error: "No camera IP set for the VISCA-over-IP camera — set it in the editor.", Query: q}
	}
	port := cam.Port
	if port == 0 {
		port = defaultViscaIPPort
	}
	addr, err := net.ResolveUDPAddr("udp", fmt.Sprintf("%s:%d", cam.IP, port))
	if err != nil {
		return ActionResult{OK: false, Error: "Bad camera address: " + err.Error(), Query: q}
	}
	conn, err := net.DialUDP("udp", nil, addr)
	if err != nil {
		return ActionResult{OK: false, Error: "Network error: " + err.Error(), Query: q}
	}
	defer conn.Close()
	_ = conn.SetWriteDeadline(time.Now().Add(1500 * time.Millisecond))
	if _, err := conn.Write(pkt); err != nil {
		return ActionResult{OK: false, Error: "Send failed: " + err.Error(), Query: q}
	}
	return ActionResult{OK: true, Query: q}
}

func (viscaIPDriver) status(cam models.Camera) (bool, string) {
	if strings.TrimSpace(cam.IP) == "" {
		return false, "Set the camera IP (its web page shows it; the factory default is 192.168.1.123)."
	}
	port := cam.Port
	if port == 0 {
		port = defaultViscaIPPort
	}
	return true, fmt.Sprintf("VISCA over IP (UDP) to %s:%d", cam.IP, port)
}
