//go:build windows

// atemusb_windows.go — Windows access to the ATEM's USB control
// interface, pure Go with NO CGo, mirroring hid_windows.go's
// discipline: SetupAPI to find the device, WinUSB (winusb.dll) to
// claim the interface and move bulk transfers, all through
// golang.org/x/sys/windows — so the .exe still cross-compiles from
// Linux with `GOOS=windows go build`.
//
// Finding the right interface takes two enumerations:
//
//   - GUID_DEVINTERFACE_USB_DEVICE lists every USB device. If an
//     ATEM (Blackmagic VID 0x1EDB + a known PID) shows up there but
//     NOT under the WinUSB interface GUID, its control interface is
//     still bound to Blackmagic's own driver — that is the
//     "driver not bound" case, and the error says so and names the
//     one-time Zadig fix.
//   - GUID_DEVINTERFACE_WINUSB lists interfaces WinUSB owns. An
//     ATEM path there is claimable; opening it can still fail when
//     another program (ATEM Software Control) already has it —
//     the "busy" case, with its own message.
//
// VID/PID are read from the device-interface path itself (it
// embeds "vid_1edb&pid_be49&mi_…" for composite devices), so no
// descriptor reads are needed before the claim. The bulk endpoint
// pair is then discovered from the claimed interface's pipes
// (stock ATEM Minis: OUT 0x02 / IN 0x82 — see atemusb.go).
package services

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	winusbDLL               = windows.NewLazySystemDLL("winusb.dll")
	procWinUsbInitialize    = winusbDLL.NewProc("WinUsb_Initialize")
	procWinUsbFree          = winusbDLL.NewProc("WinUsb_Free")
	procWinUsbQueryIface    = winusbDLL.NewProc("WinUsb_QueryInterfaceSettings")
	procWinUsbQueryPipe     = winusbDLL.NewProc("WinUsb_QueryPipe")
	procWinUsbReadPipe      = winusbDLL.NewProc("WinUsb_ReadPipe")
	procWinUsbWritePipe     = winusbDLL.NewProc("WinUsb_WritePipe")
	procWinUsbSetPipePolicy = winusbDLL.NewProc("WinUsb_SetPipePolicy")
)

// GUID_DEVINTERFACE_WINUSB {88bae032-5a81-49f0-bc3d-a4ff138216d6} —
// the device interface class WinUSB registers for interfaces it owns.
var guidWinUSB = windows.GUID{Data1: 0x88bae032, Data2: 0x5a81, Data3: 0x49f0, Data4: [8]byte{0xbc, 0x3d, 0xa4, 0xff, 0x13, 0x82, 0x16, 0xd6}}

// GUID_DEVINTERFACE_USB_DEVICE {a5dcbf10-6530-11d2-901f-00c04fb951ed} —
// every USB device on the system, whatever driver it uses.
var guidUSBDevice = windows.GUID{Data1: 0xa5dcbf10, Data2: 0x6530, Data3: 0x11d2, Data4: [8]byte{0x90, 0x1f, 0x00, 0xc0, 0x4f, 0xb9, 0x51, 0xed}}

// The three distinct things that can be wrong before a single byte
// moves, each with the plain-language message the Dashboard and
// the connection test show. Kept as package values so the wording
// lives in exactly one place.
var (
	errAtemUSBNotFound = errors.New("no ATEM found on USB — plug the ATEM into this PC with a USB-C data cable (not a charge-only cable) and make sure it is turned on")
	errAtemUSBDriver   = errors.New("an ATEM is plugged into this PC, but its USB control interface is not using the WinUSB driver, so PTZ Deck Lite cannot talk to it. One-time fix: run the free Zadig tool, choose the ATEM control interface, and install the WinUSB driver for it. After that change ATEM Software Control cannot use that interface until the driver is changed back — Ethernet control needs no driver change and stays the recommended way")
	errAtemUSBBusy     = errors.New("the ATEM's USB control interface is busy — another program already has it open. Close ATEM Software Control (and any other switcher software), then try again")
)

// errAtemUSBNeedsWindows is the non-Windows build's platform
// error (atemusb_other.go). It is declared here too — never
// returned on Windows, where USB is implemented — so shared code
// and tests can reference the symbol on every platform.
var errAtemUSBNeedsWindows = errors.New("atem usb: needs-Windows error placeholder (never returned on Windows)")

// usbPipeInformation mirrors WinUSB's USB_PIPE_INFORMATION.
type usbPipeInformation struct {
	PipeType          uint32 // 0 control, 1 isochronous, 2 bulk, 3 interrupt
	PipeID            byte
	MaximumPacketSize uint16
	Interval          byte
	_                 [2]byte // structure padding to 8 bytes
}

// usbInterfaceDescriptor mirrors USB_INTERFACE_DESCRIPTOR (9 bytes,
// packed by the API into this layout with padding).
type usbInterfaceDescriptor struct {
	Length            byte
	DescriptorType    byte
	InterfaceNumber   byte
	AlternateSetting  byte
	NumEndpoints      byte
	InterfaceClass    byte
	InterfaceSubClass byte
	InterfaceProtocol byte
	InterfaceIndex    byte
	_                 [3]byte
}

const (
	usbPipeTypeBulk   = 2
	winusbPipeTimeout = 3 // PIPE_TRANSFER_TIMEOUT policy id
)

// enumerateUSBInterfacePaths returns the device-interface paths
// registered under guid, reusing the SetupAPI walk from
// hid_windows.go (same procs, declared there).
func enumerateUSBInterfacePaths(guid windows.GUID) []string {
	r1, _, _ := procSetupDiGetClassDevs.Call(
		uintptr(unsafe.Pointer(&guid)), 0, 0,
		uintptr(digcfPresent|digcfDeviceInterface))
	if r1 == 0 || r1 == uintptr(syscall.InvalidHandle) {
		return nil
	}
	defer procSetupDiDestroyList.Call(r1)
	var out []string
	for i := 0; ; i++ {
		var iface spDeviceInterfaceData
		iface.CbSize = uint32(unsafe.Sizeof(iface))
		r, _, _ := procSetupDiEnumDeviceIfaces.Call(r1, 0, uintptr(unsafe.Pointer(&guid)), uintptr(i), uintptr(unsafe.Pointer(&iface)))
		if r == 0 {
			break
		}
		var required uint32
		procSetupDiGetIfaceDetail.Call(r1, uintptr(unsafe.Pointer(&iface)), 0, 0, uintptr(unsafe.Pointer(&required)), 0)
		if required == 0 {
			continue
		}
		buf := make([]byte, required)
		*(*uint32)(unsafe.Pointer(&buf[0])) = 8 // detail-data cbSize on 64-bit
		r, _, _ = procSetupDiGetIfaceDetail.Call(r1, uintptr(unsafe.Pointer(&iface)), uintptr(unsafe.Pointer(&buf[0])), uintptr(required), uintptr(unsafe.Pointer(&required)), 0)
		if r == 0 || len(buf) < 8 {
			continue
		}
		if path := windows.UTF16ToString((*[1 << 14]uint16)(unsafe.Pointer(&buf[4]))[:]); path != "" {
			out = append(out, path)
		}
	}
	return out
}

// atemVIDPIDInPath extracts the VID/PID a device-interface path
// embeds ("…#usb#vid_1edb&pid_be49&mi_02#…"). ok=false when the
// path does not name a Blackmagic ATEM we know.
func atemVIDPIDInPath(path string) (pid uint16, ok bool) {
	lower := strings.ToLower(path)
	vi := strings.Index(lower, "vid_")
	pi := strings.Index(lower, "pid_")
	if vi < 0 || pi < 0 || vi+8 > len(lower) || pi+8 > len(lower) {
		return 0, false
	}
	vid, err1 := strconv.ParseUint(lower[vi+4:vi+8], 16, 32)
	p, err2 := strconv.ParseUint(lower[pi+4:pi+8], 16, 32)
	if err1 != nil || err2 != nil || vid != atemUSBVendorID {
		return 0, false
	}
	pid = uint16(p)
	_, known := atemUSBProductIDs[pid]
	return pid, known
}

// dialAtemUSBBulkLink finds the ATEM's WinUSB-bound control
// interface, claims it, and returns the bulk link. The three
// failure shapes map to the three distinct errors above.
func dialAtemUSBBulkLink() (atemUSBBulkLink, atemUSBDeviceInfo, error) {
	// First: is there an ATEM on this PC at all?
	var presentPID uint16
	present := false
	for _, path := range enumerateUSBInterfacePaths(guidUSBDevice) {
		if pid, ok := atemVIDPIDInPath(path); ok {
			present, presentPID = true, pid
			break
		}
	}
	// Second: is any ATEM interface already bound to WinUSB?
	var winusbPath string
	var winusbPID uint16
	for _, path := range enumerateUSBInterfacePaths(guidWinUSB) {
		if pid, ok := atemVIDPIDInPath(path); ok {
			winusbPath, winusbPID = path, pid
			break
		}
	}
	if winusbPath == "" {
		if present {
			return nil, atemUSBDeviceInfo{}, errAtemUSBDriver
		}
		return nil, atemUSBDeviceInfo{}, errAtemUSBNotFound
	}
	info := atemUSBDeviceInfo{ProductID: winusbPID, Name: atemUSBNameForPID(winusbPID)}
	_ = presentPID

	h, err := windows.CreateFile(windows.StringToUTF16Ptr(winusbPath),
		windows.GENERIC_READ|windows.GENERIC_WRITE,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil,
		windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED, 0)
	if err != nil {
		// The interface exists and is ours to claim on paper, but
		// opening it failed — in practice another program (ATEM
		// Software Control) holds it, or its driver is wedged.
		return nil, info, fmt.Errorf("%w (open failed: %v)", errAtemUSBBusy, err)
	}
	var usbHandle uintptr
	r, _, callErr := procWinUsbInitialize.Call(uintptr(h), uintptr(unsafe.Pointer(&usbHandle)))
	if r == 0 || usbHandle == 0 {
		windows.CloseHandle(h)
		return nil, info, fmt.Errorf("%w (WinUsb_Initialize failed: %v)", errAtemUSBBusy, callErr)
	}
	link := &winUSBBulkLink{file: h, usb: usbHandle}
	outPipe, inPipe, err := link.discoverPipes()
	if err != nil {
		link.Close()
		return nil, info, err
	}
	link.outPipe, link.inPipe = outPipe, inPipe
	// Reads poll on the transport's 250 ms rhythm; give the pipe a
	// matching transfer timeout so a wedged read cannot pin the
	// read-pump goroutine forever after Close.
	link.setPipeTimeout(inPipe, 2000)
	link.setPipeTimeout(outPipe, 2000)
	return link, info, nil
}

// discoverPipes walks the claimed interface's pipes and returns
// the bulk OUT and IN endpoint addresses. Stock ATEM Minis use
// OUT 0x02 / IN 0x82; discovery (rather than hard-coding) covers
// the models whose descriptors differ.
func (l *winUSBBulkLink) discoverPipes() (outPipe, inPipe byte, err error) {
	var desc usbInterfaceDescriptor
	r, _, callErr := procWinUsbQueryIface.Call(l.usb, 0, uintptr(unsafe.Pointer(&desc)))
	if r == 0 {
		return 0, 0, fmt.Errorf("atem usb: reading the interface descriptor failed: %v", callErr)
	}
	for i := 0; i < int(desc.NumEndpoints); i++ {
		var pipe usbPipeInformation
		r, _, _ := procWinUsbQueryPipe.Call(l.usb, 0, uintptr(i), uintptr(unsafe.Pointer(&pipe)))
		if r == 0 || pipe.PipeType != usbPipeTypeBulk {
			continue
		}
		if pipe.PipeID&0x80 != 0 {
			inPipe = pipe.PipeID
		} else {
			outPipe = pipe.PipeID
		}
	}
	if outPipe == 0 || inPipe == 0 {
		return 0, 0, fmt.Errorf("atem usb: the claimed interface has no bulk endpoint pair (out=0x%02x in=0x%02x) — is this really the ATEM control interface?", outPipe, inPipe)
	}
	return outPipe, inPipe, nil
}

func (l *winUSBBulkLink) setPipeTimeout(pipe byte, ms uint32) {
	procWinUsbSetPipePolicy.Call(l.usb, uintptr(pipe), winusbPipeTimeout,
		uintptr(unsafe.Sizeof(ms)), uintptr(unsafe.Pointer(&ms)))
}

// winUSBBulkLink is the claimed control interface: one WinUSB
// handle, one bulk pipe each way.
type winUSBBulkLink struct {
	file    windows.Handle
	usb     uintptr
	outPipe byte
	inPipe  byte
}

func (l *winUSBBulkLink) WriteTransfer(b []byte) error {
	var ptr unsafe.Pointer
	if len(b) > 0 {
		ptr = unsafe.Pointer(&b[0])
	}
	var written uint32
	r, _, callErr := procWinUsbWritePipe.Call(l.usb, uintptr(l.outPipe), uintptr(ptr), uintptr(len(b)), uintptr(unsafe.Pointer(&written)), 0)
	if r == 0 {
		return fmt.Errorf("atem usb: bulk OUT transfer failed: %v", callErr)
	}
	return nil
}

func (l *winUSBBulkLink) ReadTransfer() ([]byte, error) {
	buf := make([]byte, 16384)
	var read uint32
	r, _, callErr := procWinUsbReadPipe.Call(l.usb, uintptr(l.inPipe), uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&read)), 0)
	if r == 0 {
		return nil, fmt.Errorf("atem usb: bulk IN transfer failed: %v", callErr)
	}
	return buf[:read], nil
}

func (l *winUSBBulkLink) Close() error {
	if l.usb != 0 {
		procWinUsbFree.Call(l.usb)
		l.usb = 0
	}
	if l.file != 0 {
		err := windows.CloseHandle(l.file)
		l.file = 0
		return err
	}
	return nil
}
