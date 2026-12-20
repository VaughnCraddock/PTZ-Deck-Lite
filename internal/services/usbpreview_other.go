//go:build !windows && !linux

package services

import (
	"context"
	"errors"
	"os/exec"
)

func usbCaptureCommand(context.Context, string) (*exec.Cmd, error) {
	return nil, errors.New("USB preview is supported on Windows and Linux")
}
