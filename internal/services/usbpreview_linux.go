package services

import (
	"context"
	"errors"
	"os/exec"
)

func usbCaptureCommand(ctx context.Context, device string) (*exec.Cmd, error) {
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		return nil, errors.New("USB preview on Linux requires ffmpeg on the controller PC")
	}
	return exec.CommandContext(ctx, ffmpeg, "-nostdin", "-hide_banner", "-loglevel", "error",
		"-f", "video4linux2", "-i", device, "-an", "-vf", "fps=12,scale='min(960,iw)':-2",
		"-c:v", "mjpeg", "-f", "mpjpeg", "-boundary_tag", "ptz", "pipe:1"), nil
}
