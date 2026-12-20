package services

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func uvcListDevices() ([]uvcDevice, error) {
	entries, err := os.ReadDir("/dev")
	if err != nil {
		return nil, err
	}
	devices := []uvcDevice{}
	videoNode := regexp.MustCompile(`^video\d+$`)
	for _, entry := range entries {
		if videoNode.MatchString(entry.Name()) {
			path := filepath.Join("/dev", entry.Name())
			label := path
			name, _ := os.ReadFile(filepath.Join("/sys/class/video4linux", entry.Name(), "name"))
			if name := strings.TrimSpace(string(name)); name != "" {
				label = name + " (" + path + ")"
			}
			devices = append(devices, uvcDevice{Path: path, Label: label})
		}
	}
	return devices, nil
}
