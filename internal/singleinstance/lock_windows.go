//go:build windows

package singleinstance

import (
	"syscall"
	"unsafe"
)

var (
	kernel32        = syscall.NewLazyDLL("kernel32.dll")
	procCreateMutex = kernel32.NewProc("CreateMutexW")
	procCloseHandle = kernel32.NewProc("CloseHandle")
)

const errorAlreadyExists = 183

// Acquire creates a Windows named mutex to ensure only one server instance runs.
// Returns (releaseFn, alreadyRunning, err).
func Acquire(name string) (func(), bool, error) {
	ptr, err := syscall.UTF16PtrFromString(name)
	if err != nil {
		return nil, false, err
	}
	handle, _, callErr := procCreateMutex.Call(0, 0, uintptr(unsafe.Pointer(ptr)))
	if handle == 0 {
		return nil, false, callErr
	}
	if callErr == syscall.Errno(errorAlreadyExists) {
		_, _, _ = procCloseHandle.Call(handle)
		return nil, true, nil
	}
	release := func() {
		_, _, _ = procCloseHandle.Call(handle)
	}
	return release, false, nil
}
