//go:build !windows

// prompt_other.go — non-Windows builds have no GUI prompt: the
// already-running question is printed to the console and the
// answer defaults to Cancel — the safe side. No stop signal is
// sent, the running copy is untouched, and this copy exits quietly.
package services

import (
	"fmt"
)

func platPromptAlreadyRunning() promptChoice {
	fmt.Println("PTZ Deck Lite is already running. (On this platform there is no prompt, so this copy will close and leave the running copy as it is.)")
	return promptCancel
}

func platNotifyInstance(msg string) {
	fmt.Println(msg)
}
