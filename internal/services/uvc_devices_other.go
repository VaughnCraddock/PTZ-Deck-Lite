//go:build !windows && !linux

package services

import "errors"

func uvcListDevices() ([]uvcDevice, error) {
	return nil, errors.New("USB camera discovery is available on Windows and Linux")
}
