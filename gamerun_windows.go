//go:build windows

package main

import (
	"errors"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformGameRunning() bool {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return false
	}
	defer windows.CloseHandle(snapshot)

	var process windows.ProcessEntry32
	process.Size = uint32(unsafe.Sizeof(process))
	if err := windows.Process32First(snapshot, &process); err != nil {
		return false
	}
	for {
		if isMarvelRivalsProcess(windows.UTF16ToString(process.ExeFile[:])) {
			return true
		}
		if err := windows.Process32Next(snapshot, &process); err != nil {
			if errors.Is(err, windows.ERROR_NO_MORE_FILES) {
				return false
			}
			return false
		}
	}
}
