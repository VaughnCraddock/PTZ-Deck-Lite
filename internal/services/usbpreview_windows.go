package services

import (
	"context"
	_ "embed"
	"encoding/base64"
	"encoding/binary"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unicode/utf16"
)

//go:embed usbpreview.ps1
var windowsCaptureScript string

func usbCaptureCommand(ctx context.Context, device string) (*exec.Cmd, error) {
	// Use the system Windows PowerShell and WinRT camera APIs. The selected
	// device is data in the environment, never interpolated into the script.
	exe := filepath.Join(os.Getenv("SystemRoot"), "System32", "WindowsPowerShell", "v1.0", "powershell.exe")
	units := utf16.Encode([]rune(windowsCaptureScript))
	script := make([]byte, len(units)*2)
	for i, unit := range units {
		binary.LittleEndian.PutUint16(script[2*i:], unit)
	}
	cmd := exec.CommandContext(ctx, exe, "-NoProfile", "-NonInteractive", "-OutputFormat", "Text", "-EncodedCommand", base64.StdEncoding.EncodeToString(script))
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "PTZ_USB_PREVIEW_DEVICE="+device)
	return cmd, nil
}
