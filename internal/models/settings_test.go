package models

import (
	"sync"
	"testing"
)

func TestButtonReadsDoNotModifyMissingActions(t *testing.T) {
	deck, pad := &Button{Key: 0}, &Button{Key: 0}
	s := &Settings{Buttons: []*Button{deck}, NumPad: NumPadSettings{Keys: []*Button{pad}}}
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 20 {
				if s.Button(0).Action.Type != "none" || s.NumPadButton(0).Action.Type != "none" {
					t.Error("missing action should read as none")
				}
			}
		}()
	}
	wg.Wait()
	if deck.Action != nil || pad.Action != nil {
		t.Fatal("reading a button must not mutate the stored action")
	}
}
