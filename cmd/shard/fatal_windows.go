package main

import (
	"syscall"
	"unsafe"
)

// fatal reports a startup error in a message box: a GUI build has no console.
func fatal(err error) {
	user32 := syscall.NewLazyDLL("user32.dll")
	title, _ := syscall.UTF16PtrFromString("shard")
	text, _ := syscall.UTF16PtrFromString(err.Error())
	const mbIconError = 0x10
	_, _, _ = user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), mbIconError)
	syscall.Exit(1)
}

// firstInstance takes a named mutex for the life of the process and reports
// whether no other shard (with the same app dir) holds it. A second instance
// must not start an engine: it only forwards its arguments and exits.
func firstInstance(name string) bool {
	kernel32 := syscall.NewLazyDLL("kernel32.dll")
	n, _ := syscall.UTF16PtrFromString(name)
	h, _, err := kernel32.NewProc("CreateMutexW").Call(0, 0, uintptr(unsafe.Pointer(n)))
	const errorAlreadyExists = 183
	return h == 0 || err != syscall.Errno(errorAlreadyExists)
}
