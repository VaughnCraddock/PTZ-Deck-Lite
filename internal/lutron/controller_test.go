package lutron

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/duncanite/go-lutron/leap"
	"github.com/duncanite/go-lutron/leap/leaptest"
)

func TestPairing(t *testing.T) {
	hub := leaptest.New()
	defer hub.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := leap.DialTLS(ctx, hub.PairingAddr(), hub.Bootstrap())
	if err != nil {
		t.Fatal(err)
	}
	creds, err := completePairing(ctx, conn, hub.Addr(), hub.Press)
	if err != nil {
		t.Fatal(err)
	}
	if len(creds.Certificate) == 0 || len(creds.Key) == 0 || len(creds.Root) == 0 {
		t.Fatal("incomplete bond")
	}
}

func TestLights(t *testing.T) {
	for _, deviceType := range []string{"WallSwitch", "DivaSmartSwitch"} {
		t.Run(deviceType, func(t *testing.T) { testSwitch(t, deviceType) })
	}
}

func testSwitch(t *testing.T, deviceType string) {
	hub := leaptest.New()
	defer hub.Close()
	hub.Set("/device", "MultipleDeviceDefinition", json.RawMessage(`{"Devices":[
 {"href":"/device/1","SerialNumber":1234,"DeviceType":"SmartBridge"},
 {"href":"/device/2","FullyQualifiedName":["Hall","Lights"],"DeviceType":"`+deviceType+`","LocalZones":[{"href":"/zone/5"}]},
 {"href":"/device/3","DeviceType":"PaddleSwitchPico"},
 {"href":"/device/4","DeviceType":"CasetaFanSpeedController","LocalZones":[{"href":"/zone/6"}]}
 ]}`))
	hub.Set("/button", "MultipleButtonDefinition", map[string]any{"Buttons": []any{}})
	off := json.RawMessage(`{"ZoneStatus":{"Zone":{"href":"/zone/5"},"Level":0}}`)
	on := json.RawMessage(`{"ZoneStatus":{"Zone":{"href":"/zone/5"},"Level":100}}`)
	hub.Set("/zone/5/status", "OneZoneStatus", off)
	hub.Set("/zone/6/status", "OneZoneStatus", map[string]any{})
	changed := make(chan struct{}, 10)
	ctx, cancel := context.WithCancel(t.Context())
	c := Controller{status: Status{Enabled: true}, session: ctx, cancel: cancel, changed: func() { changed <- struct{}{} }}
	defer c.Close()
	go c.run(ctx, config{true, hub.Addr(), hub.Credentials()})
	wait := func() {
		t.Helper()
		select {
		case <-changed:
		case <-time.After(4 * time.Second):
			t.Fatal("no change")
		}
	}
	wait()
	first := c.Status()
	if !first.Connected || len(first.Lights) != 1 || first.Lights[0].Name != "Hall / Lights" || first.Lights[0].On == nil || *first.Lights[0].On {
		t.Fatalf("unexpected status %+v", first)
	}
	if c.Command("6", "lutron-on") == nil {
		t.Fatal("accepted fan")
	}
	if err := c.Command("5", "lutron-toggle"); err != nil {
		t.Fatal(err)
	}
	hub.Set("/zone/5/status", "OneZoneStatus", on)
	hub.Unsolicited("/zone/5/status", "OneZoneStatus", on)
	wait()
	if !*c.Status().Lights[0].On || *first.Lights[0].On {
		t.Fatal("wall change failed")
	}
	for _, action := range []string{"lutron-toggle", "lutron-on", "lutron-off"} {
		if err := c.Command("5", action); err != nil {
			t.Fatal(err)
		}
	}
	cmds := hub.Commands()
	if len(cmds) != 4 {
		t.Fatalf("unexpected commands %+v", cmds)
	}
	for i, value := range []string{"100", "0", "100", "0"} {
		if cmds[i].URL != "/zone/5/commandprocessor" || !bytes.Contains(cmds[i].Body, []byte(`"Value":`+value)) {
			t.Fatalf("bad command %s", cmds[i].Body)
		}
	}
	hub.Drop()
	wait()
	if c.Status().Connected || c.Command("5", "lutron-on") == nil {
		t.Fatal("still connected")
	}
}

func TestLocalBond(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lutron.dat")
	var c Controller
	if err := c.Start(path, func() {}); err != nil {
		t.Fatal(err)
	}
	if c.Status().Enabled || c.Command("5", "lutron-on") == nil || c.Pair("192.168.1.1") == nil {
		t.Fatal("enabled by default")
	}
	if err := c.Enable(true); err != nil {
		t.Fatal(err)
	}
	if c.Pair("example.com") == nil {
		t.Fatal("accepted non-local address")
	}
	c.cfg.Credentials = &leap.Credentials{Key: []byte("private material")}
	if err := c.Enable(false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 {
		t.Fatal("missing file")
	}
	var restored Controller
	if err = restored.Start(path, func() {}); err != nil {
		t.Fatal(err)
	}
	if restored.Status().Enabled || string(restored.cfg.Credentials.Key) != "private material" {
		t.Fatal("bond lost")
	}
	public, _ := json.Marshal(restored.Status())
	if bytes.Contains(public, []byte("Key")) {
		t.Fatal("private key exported")
	}
}
