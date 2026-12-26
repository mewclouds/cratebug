package workspace

import (
	"errors"
	"fmt"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func init() { RecycleBin = recycleWindows }

var (
	ole32            = windows.NewLazySystemDLL("ole32.dll")
	shell32          = windows.NewLazySystemDLL("shell32.dll")
	coInitializeEx   = ole32.NewProc("CoInitializeEx")
	coUninitialize   = ole32.NewProc("CoUninitialize")
	coCreateInstance = ole32.NewProc("CoCreateInstance")
	createShellItem  = shell32.NewProc("SHCreateItemFromParsingName")

	fileOperationClass = windows.GUID{Data1: 0x3ad05575, Data2: 0x8857, Data3: 0x4850, Data4: [8]byte{0x92, 0x77, 0x11, 0xb8, 0x5b, 0xdb, 0x8e, 0x09}}
	fileOperationIID   = windows.GUID{Data1: 0x947aab5f, Data2: 0x0a5c, Data3: 0x4c13, Data4: [8]byte{0xb4, 0xd6, 0x4b, 0xf7, 0x83, 0x6f, 0xc9, 0xf8}}
	shellItemIID       = windows.GUID{Data1: 0x43826d1e, Data2: 0xe718, Data3: 0x42ee, Data4: [8]byte{0xbc, 0x55, 0xa1, 0xe2, 0x61, 0xc3, 0x7b, 0xfe}}
)

type fileOperation struct{ methods *[23]uintptr }
type shellItem struct{ methods *[3]uintptr }

func recycleWindows(paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const apartmentThreaded = 2
	hr, _, _ := coInitializeEx.Call(0, apartmentThreaded)
	if err := shellResult("initialize Windows Shell", hr); err != nil {
		return err
	}
	defer coUninitialize.Call()

	var operation *fileOperation
	const inProcessServer = 1
	hr, _, _ = coCreateInstance.Call(uintptr(unsafe.Pointer(&fileOperationClass)), 0, inProcessServer,
		uintptr(unsafe.Pointer(&fileOperationIID)), uintptr(unsafe.Pointer(&operation)))
	if err := shellResult("open Windows Recycle Bin operation", hr); err != nil {
		return err
	}
	handle := uintptr(unsafe.Pointer(operation))
	const release, setFlags, deleteItem, perform, operationAborted = 2, 5, 18, 21, 22
	defer syscall.SyscallN(operation.methods[release], handle)

	// Keep the Shell's confirmation so an unavailable bin cannot turn
	// recycling into a silent permanent deletion.
	const recycleOnDelete = 0x00080000
	const allowUndo = 0x0040
	const noConnectedElements = 0x2000
	hr, _, _ = syscall.SyscallN(operation.methods[setFlags], handle, recycleOnDelete|allowUndo|noConnectedElements)
	if err := shellResult("set Recycle Bin operation flags", hr); err != nil {
		return err
	}
	for _, path := range paths {
		name, err := windows.UTF16PtrFromString(path)
		if err != nil {
			return err
		}
		var item *shellItem
		hr, _, _ = createShellItem.Call(uintptr(unsafe.Pointer(name)), 0,
			uintptr(unsafe.Pointer(&shellItemIID)), uintptr(unsafe.Pointer(&item)))
		if err := shellResult("locate "+path, hr); err != nil {
			return err
		}
		hr, _, _ = syscall.SyscallN(operation.methods[deleteItem], handle, uintptr(unsafe.Pointer(item)), 0)
		syscall.SyscallN(item.methods[release], uintptr(unsafe.Pointer(item)))
		if err := shellResult("queue "+path+" for recycling", hr); err != nil {
			return err
		}
	}
	hr, _, _ = syscall.SyscallN(operation.methods[perform], handle)
	if err := shellResult("send items to the Recycle Bin", hr); err != nil {
		return err
	}
	var aborted int32
	hr, _, _ = syscall.SyscallN(operation.methods[operationAborted], handle, uintptr(unsafe.Pointer(&aborted)))
	if err := shellResult("check Recycle Bin result", hr); err != nil {
		return err
	}
	if aborted != 0 {
		return errors.New("Windows did not finish sending all items to the Recycle Bin")
	}
	return nil
}

func shellResult(action string, result uintptr) error {
	if int32(result) < 0 {
		return fmt.Errorf("%s: Windows returned 0x%08X", action, uint32(result))
	}
	return nil
}
