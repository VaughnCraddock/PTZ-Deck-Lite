package services

import (
	"testing"

	"ptzdecklite/internal/models"
)

func TestLightKeysDisabledAndRelease(t *testing.T) {
	a := &models.Action{Type: "lutron-toggle", LutronZone: "5"}
	b := &models.Button{Label: "Hall", Color: "#111111", Action: a}
	if result := runCameraAction(models.Camera{}, a, "down", nil); result.OK || result.Error != "Lutron is disabled" {
		t.Fatalf("unexpected result %+v", result)
	}
	if result := runCameraAction(models.Camera{}, a, "up", nil); !result.OK || !result.Skipped {
		t.Fatal("release must not send another command")
	}
	if lightButton(b).Label != "Disabled" || b.Label != "Hall" || b.Action.LutronZone != "5" {
		t.Fatal("disabled key changed saved assignment")
	}
}
