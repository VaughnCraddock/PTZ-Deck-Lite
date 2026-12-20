package services

import (
	"cmp"
	"slices"
	"strings"

	"golang.org/x/sys/windows"
)

// KSCATEGORY_VIDEO_CAMERA identifies video camera interfaces, including the
// camera function of a composite USB device with a separate microphone.
var videoCameraInterface = windows.GUID{Data1: 0xe5323777, Data2: 0xf976, Data3: 0x4f5b, Data4: [8]byte{0x9b, 0x55, 0xb9, 0x46, 0x99, 0xc4, 0x6e, 0x44}}

func uvcListDevices() ([]uvcDevice, error) {
	set, err := windows.SetupDiGetClassDevsEx(&videoCameraInterface, "", 0,
		windows.DIGCF_PRESENT|windows.DIGCF_DEVICEINTERFACE, 0, "")
	if err != nil {
		return nil, err
	}
	defer set.Close()
	devices := []uvcDevice{}
	for i := 0; ; i++ {
		device, err := set.EnumDeviceInfo(i)
		if err == windows.ERROR_NO_MORE_ITEMS {
			break
		}
		if err != nil {
			return nil, err
		}
		id, err := set.DeviceInstanceID(device)
		if err == windows.ERROR_NO_SUCH_DEVINST {
			continue // Unplugged during the scan.
		}
		if err != nil {
			return nil, err
		}
		if !strings.HasPrefix(strings.ToUpper(id), `USB\`) {
			continue
		}
		label := id
		for _, property := range []windows.SPDRP{windows.SPDRP_FRIENDLYNAME, windows.SPDRP_DEVICEDESC} {
			value, _ := set.DeviceRegistryProperty(device, property)
			if name, ok := value.(string); ok && name != "" {
				label = name
				break
			}
		}
		devices = append(devices, uvcDevice{Path: id, Label: label})
	}
	slices.SortFunc(devices, func(a, b uvcDevice) int {
		return cmp.Or(cmp.Compare(a.Label, b.Label), cmp.Compare(a.Path, b.Path))
	})
	return devices, nil
}
