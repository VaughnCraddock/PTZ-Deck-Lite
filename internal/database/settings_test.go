package database

import "testing"

func TestLoadNodeSettings(t *testing.T) {
	t.Setenv("PTZ_SETTINGS", "testdata/node-settings.json")
	store := NewStore(t.Logf)
	s := store.Load()
	if s.Camera.Type != "ptzoptics-http" {
		t.Fatalf("camera type = %s", s.Camera.Type)
	}
	if s.SerialDevice.ComPort != "COM3" {
		t.Fatalf("serial device = %+v", s.SerialDevice)
	}
	if len(s.Buttons) < 10 {
		t.Fatalf("buttons = %d", len(s.Buttons))
	}
	if s.Button(0).Action.Type != "move-up" {
		t.Fatalf("button 0 action = %s", s.Button(0).Action.Type)
	}
}
