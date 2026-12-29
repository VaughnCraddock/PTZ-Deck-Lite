//go:build windows

// hid_windows.go — Windows USB-HID plumbing with NO C code (no CGo).
// It calls the same Windows DLLs the official stack uses — setupapi.dll to
// find HID devices, hid.dll for attributes/feature reports, and ordinary
// file I/O for the data reports — all through Go's syscall layer
// (golang.org/x/sys/windows). That's what lets this Windows .exe be
// cross-compiled from a Linux machine: `GOOS=windows go build` just works.
// (Most Go HID libraries wrap a C library and would need a Windows C
// toolchain in the build — we avoided that on purpose.)
// The "//go:build windows" line at the top is a build constraint: this
// file only compiles into Windows builds.
package services

import (
	"fmt"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Windows HID transport built directly on SetupAPI + hid.dll through
// syscalls — pure Go, NO CGo — so the Windows exe cross-compiles from any
// machine with `GOOS=windows go build` and ships as one static file.

var (
	hidDLL                      = windows.NewLazySystemDLL("hid.dll")
	setupapiDLL                 = windows.NewLazySystemDLL("setupapi.dll")
	procHidDGetAttrs            = hidDLL.NewProc("HidD_GetAttributes")
	procHidDSetFeature          = hidDLL.NewProc("HidD_SetFeature")
	procHidDGetSerial           = hidDLL.NewProc("HidD_GetSerialNumberString")
	procHidDGetPreparsed        = hidDLL.NewProc("HidD_GetPreparsedData")
	procHidDFreePreparsed       = hidDLL.NewProc("HidD_FreePreparsedData")
	procHidPGetCaps             = hidDLL.NewProc("HidP_GetCaps")
	procSetupDiGetClassDevs     = setupapiDLL.NewProc("SetupDiGetClassDevsW")
	procSetupDiEnumDeviceIfaces = setupapiDLL.NewProc("SetupDiEnumDeviceInterfaces")
	procSetupDiGetIfaceDetail   = setupapiDLL.NewProc("SetupDiGetDeviceInterfaceDetailW")
	procSetupDiDestroyList      = setupapiDLL.NewProc("SetupDiDestroyDeviceInfoList")
)

// GUID_DEVINTERFACE_HID {4d1e55b2-f16f-11cf-88cb-001111000030}
var guidHID = windows.GUID{Data1: 0x4d1e55b2, Data2: 0xf16f, Data3: 0x11cf, Data4: [8]byte{0x88, 0xcb, 0x00, 0x11, 0x11, 0x00, 0x00, 0x30}}

const (
	digcfPresent         = 0x00000002
	digcfDeviceInterface = 0x00000010
)

type spDeviceInterfaceData struct {
	CbSize   uint32
	GUID     windows.GUID
	Flags    uint32
	Reserved uintptr
}

type hiddAttributes struct {
	Size          uint32
	VendorID      uint16
	ProductID     uint16
	VersionNumber uint16
}

// hidpCaps mirrors HIDP_CAPS (hidpi.h): every field is a USHORT.
type hidpCaps struct {
	Usage                     uint16
	UsagePage                 uint16
	InputReportByteLength     uint16
	OutputReportByteLength    uint16
	FeatureReportByteLength   uint16
	Reserved                  [17]uint16
	NumberLinkCollectionNodes uint16
	NumberInputButtonCaps     uint16
	NumberInputValueCaps      uint16
	NumberInputDataIndices    uint16
	NumberOutputButtonCaps    uint16
	NumberOutputValueCaps     uint16
	NumberOutputDataIndices   uint16
	NumberFeatureButtonCaps   uint16
	NumberFeatureValueCaps    uint16
	NumberFeatureDataIndices  uint16
}

// hidpStatusSuccess is HIDP_STATUS_SUCCESS from hidpi.h.
const hidpStatusSuccess = 0x00110000

// usageOf reads a handle's top-level collection usage and usage page.
func usageOf(h windows.Handle) (uint16, uint16) {
	var preparsed uintptr
	r, _, _ := procHidDGetPreparsed.Call(uintptr(h), uintptr(unsafe.Pointer(&preparsed)))
	if r == 0 || preparsed == 0 {
		return 0, 0
	}
	defer procHidDFreePreparsed.Call(preparsed)
	var caps hidpCaps
	status, _, _ := procHidPGetCaps.Call(preparsed, uintptr(unsafe.Pointer(&caps)))
	if int32(status) != hidpStatusSuccess {
		return 0, 0
	}
	return caps.UsagePage, caps.Usage
}

func init() {
	hidEnumerateFn = enumerateHID
	hidOpenFn = openHID
}

func enumerateHID() []hidDeviceInfo {
	r1, _, _ := procSetupDiGetClassDevs.Call(
		uintptr(unsafe.Pointer(&guidHID)), 0, 0,
		uintptr(digcfPresent|digcfDeviceInterface))
	if r1 == 0 || r1 == uintptr(syscall.InvalidHandle) {
		return nil
	}
	defer procSetupDiDestroyList.Call(r1)
	var out []hidDeviceInfo
	for i := 0; ; i++ {
		var iface spDeviceInterfaceData
		iface.CbSize = uint32(unsafe.Sizeof(iface))
		r, _, _ := procSetupDiEnumDeviceIfaces.Call(r1, 0, uintptr(unsafe.Pointer(&guidHID)), uintptr(i), uintptr(unsafe.Pointer(&iface)))
		if r == 0 {
			break
		}
		var required uint32
		procSetupDiGetIfaceDetail.Call(r1, uintptr(unsafe.Pointer(&iface)), 0, 0, uintptr(unsafe.Pointer(&required)), 0)
		if required == 0 {
			continue
		}
		buf := make([]byte, required)
		// SP_DEVICE_INTERFACE_DETAIL_DATA: first field is cbSize (8 on 64-bit).
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8
		r, _, _ = procSetupDiGetIfaceDetail.Call(r1, uintptr(unsafe.Pointer(&iface)), uintptr(unsafe.Pointer(&buf[0])), uintptr(required), uintptr(unsafe.Pointer(&required)), 0)
		if r == 0 || len(buf) < 8 {
			continue
		}
		path := windows.UTF16ToString((*[1 << 14]uint16)(unsafe.Pointer(&buf[4]))[:])
		if path == "" {
			continue
		}
		// Open briefly to read VID/PID.
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
		if err != nil {
			// The vendor-specific collection may deny access; try read-only.
			h, err = windows.CreateFile(windows.StringToUTF16Ptr(path), 0, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
			if err != nil {
				continue
			}
		}
		attrs := hiddAttributes{Size: uint32(unsafe.Sizeof(hiddAttributes{}))}
		r, _, _ = procHidDGetAttrs.Call(uintptr(h), uintptr(unsafe.Pointer(&attrs)))
		if r == 0 {
			windows.CloseHandle(h)
			continue
		}
		serial := ""
		sbuf := make([]uint16, 128)
		if r, _, _ := procHidDGetSerial.Call(uintptr(h), uintptr(unsafe.Pointer(&sbuf[0])), uintptr(len(sbuf)*2)); r != 0 {
			serial = windows.UTF16ToString(sbuf)
		}
		usagePage, usage := usageOf(h)
		windows.CloseHandle(h)
		out = append(out, hidDeviceInfo{Path: path, VendorID: attrs.VendorID, ProductID: attrs.ProductID, Serial: serial, UsagePage: usagePage, Usage: usage})
	}
	return out
}

type winTransport struct {
	handle windows.Handle
}

func openHID(path string) (hidTransport, error) {
	h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.GENERIC_READ|windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		return nil, fmt.Errorf("open deck: %w", err)
	}
	return &winTransport{handle: h}, nil
}

func (t *winTransport) Write(data []byte) error {
	// Stream Deck output reports are full-length writes; use overlapped I/O
	// so a busy device can't hang the repaint loop forever.
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(event)
	ov := windows.Overlapped{HEvent: event}
	var written uint32
	err = windows.WriteFile(t.handle, data, &written, &ov)
	if err == windows.ERROR_IO_PENDING {
		err = windows.GetOverlappedResult(t.handle, &ov, &written, true)
	}
	return err
}

func (t *winTransport) SetFeature(data []byte) error {
	r, _, callErr := procHidDSetFeature.Call(uintptr(t.handle), uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	if r == 0 {
		return fmt.Errorf("HidD_SetFeature: %v", callErr)
	}
	return nil
}

func (t *winTransport) ReadLoop(onReport func([]byte)) {
	t.ReadLoopSize(1024, onReport)
}

func (t *winTransport) ReadLoopSize(size int, onReport func([]byte)) {
	if size < 1 {
		return
	}
	buf := make([]byte, size)
	for {
		// The handle was opened with FILE_FLAG_OVERLAPPED, so the read must
		// pass an Overlapped struct with an event — a nil overlapped pointer
		// makes ReadFile fail instantly and no key report is ever delivered.
		event, err := windows.CreateEvent(nil, 1, 0, nil)
		if err != nil {
			return
		}
		ov := windows.Overlapped{HEvent: event}
		var read uint32
		err = windows.ReadFile(t.handle, buf, &read, &ov)
		if err == windows.ERROR_IO_PENDING {
			err = windows.GetOverlappedResult(t.handle, &ov, &read, true)
		}
		windows.CloseHandle(event)
		if err != nil {
			logf("[deck] HID read stopped: %v (report size %d)", err, size)
			return
		}
		if read > 0 {
			cp := make([]byte, read)
			copy(cp, buf[:read])
			onReport(cp)
		}
	}
}

func (t *winTransport) Close() error {
	return windows.CloseHandle(t.handle)
}
