package services

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
	"ptzdecklite/internal/database"
)

type packagedStartup struct{}

func startupHelperPresent() bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	info, err := os.Stat(filepath.Join(filepath.Dir(exe), "PTZDeckStartup.exe"))
	return err == nil && info.Mode().IsRegular()
}

func hasPackageIdentity() bool {
	proc := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetCurrentPackageFullName")
	if proc.Find() != nil {
		return false
	}
	var length uint32
	code, _, _ := proc.Call(uintptr(unsafe.Pointer(&length)), 0)
	return code == uintptr(windows.ERROR_INSUFFICIENT_BUFFER)
}
func packageTask(op string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(filepath.Join(filepath.Dir(exe), "PTZDeckStartup.exe"), op)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	err = cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 3 {
		return errors.New("Windows controls this startup entry. Check Settings > Apps > Startup or your administrator's policy")
	}
	if err != nil {
		return fmt.Errorf("Windows startup task (%s): %w", op, err)
	}
	return nil
}
func (packagedStartup) Enable(string) error { return packageTask("enable") }
func (packagedStartup) Disable() error      { return packageTask("disable") }
func (packagedStartup) Current() (string, bool) {
	exe, _ := os.Executable()
	return autostartCommand(exe), packageTask("status") == nil
}

func configureStoreLaunch(interactive bool) (background bool) {
	prefs := filepath.Join(store.Dir(), "store-background-choice")
	value, err := os.ReadFile(prefs)
	if err == nil {
		background = string(value) == "yes"
	} else if os.IsNotExist(err) && interactive {
		choice := platMessageBox("Keep PTZ Deck Lite running in the notification area when you close its window? Your Stream Deck and web controls will stay available. Choose Quit from the tray to stop the app.", "Background operation", mbYesNoCancel|mbIconQuestion|mbSetForeground)
		if choice == idYes || choice == idNo {
			background = choice == idYes
			value = []byte("no")
			if background {
				value = []byte("yes")
			}
			if err := database.WriteAtomic(prefs, value); err != nil {
				platNotifyInstance("Could not save the background preference: " + err.Error())
			}
		}
	}
	_, enabled := autostartProd.Current()
	settings.StartOnLogin = enabled
	marker := filepath.Join(store.Dir(), "store-startup-choice")
	if _, err := os.Stat(marker); interactive && startupHelperPresent() && os.IsNotExist(err) {
		choice := platMessageBox("Start PTZ Deck Lite automatically when you sign in to Windows? You can change this later in Settings.", "Start at sign-in", mbYesNoCancel|mbIconQuestion|mbSetForeground)
		if choice != idYes && choice != idNo {
			return
		}
		if choice == idYes && !enabled {
			err = autostartProd.Enable("")
		} else if choice == idNo && enabled {
			err = autostartProd.Disable()
		} else {
			err = nil
		}
		if err != nil {
			platNotifyInstance(err.Error())
			return
		}
		settings.StartOnLogin = choice == idYes
		if err := database.WriteAtomic(marker, []byte("answered")); err != nil {
			platNotifyInstance(err.Error())
		}
	}
	return
}
