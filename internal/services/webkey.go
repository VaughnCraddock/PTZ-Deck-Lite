// webkey.go — web-grid key presses + the dead-man watchdog (v2.0.0).
// A phone can lose Wi-Fi, lock, or close the page between a
// hold-to-move press and its release. If no heartbeat or release
// arrives within watchdogTimeout, the server synthesizes the key-up
// itself so the camera stops. Physical deck presses never come
// through here and are unaffected.
package services

import (
	"sync"
	"time"

	"ptzdecklite/internal/models"
)

const watchdogTimeout = 1500 * time.Millisecond

type webHold struct {
	key       int
	momentary bool
	lastBeat  time.Time
}

var (
	webKeyMu sync.Mutex
	webHolds = map[int]*webHold{}
)

// synthesizeKeyUp is indirected for tests; production sends the
// key-up through the same handleKey path as everything else.
var synthesizeKeyUp = func(key int) {
	handleKey(key, "up", "web watchdog")
}

// webKeyDown registers a web press; webKeyBeat refreshes it;
// webKeyUp clears it.
func webKeyDown(key int, actionType string, now time.Time) {
	webKeyMu.Lock()
	defer webKeyMu.Unlock()
	// A serial button may have a release command that stops the boom.
	// Watch it even for one-shot buttons, whose empty release is a no-op.
	hold := models.IsMomentaryAction(actionType) || actionType == "serial-send"
	webHolds[key] = &webHold{key: key, momentary: hold, lastBeat: now}
}

func webKeyBeat(key int, now time.Time) {
	webKeyMu.Lock()
	defer webKeyMu.Unlock()
	if h, ok := webHolds[key]; ok {
		h.lastBeat = now
	}
}

func webKeyUp(key int) {
	webKeyMu.Lock()
	defer webKeyMu.Unlock()
	delete(webHolds, key)
}

// deckKeyHeld is indirected for tests; production asks the physical
// deck's tracked key state (deck.go keyHeld).
var deckKeyHeld = func(key int) bool { return deck.keyHeld(key) }

// watchdogCheck fires synthesized key-ups for every expired momentary
// web hold. Returns the keys it released (for tests and the log).
//
// Finding 8 (safe part): holds are keyed by key number only, so if
// the operator is ALSO holding that same key on the physical deck, a
// synthesized web key-up would stop a move the deck is still
// commanding. When the deck holds the key, skip the synthesis and
// keep the web hold registered — the deck's own key-up ends the
// move, and a later watchdog pass re-checks.
func watchdogCheck(now time.Time) []int {
	webKeyMu.Lock()
	var expired []int
	for k, h := range webHolds {
		if h.momentary && now.Sub(h.lastBeat) > watchdogTimeout {
			if deckKeyHeld(k) {
				continue // physical deck still holds it — not ours to release
			}
			expired = append(expired, k)
			delete(webHolds, k)
		}
	}
	webKeyMu.Unlock()
	for _, k := range expired {
		logf("[watchdog] Web key #%d had no release/heartbeat for %s — sending stop", k+1, watchdogTimeout)
		synthesizeKeyUp(k)
	}
	return expired
}

func startWatchdog() {
	go func() {
		t := time.NewTicker(250 * time.Millisecond)
		defer t.Stop()
		for now := range t.C {
			watchdogCheck(now)
		}
	}()
}
