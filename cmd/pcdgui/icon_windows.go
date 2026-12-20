// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"log"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GoGPU does not apply WithIcon to Win32 windows. Use the same icon group
// as Explorer, selecting the system's small and large icon sizes.
func styleWindow() {
	var module windows.Handle
	if err := windows.GetModuleHandleEx(windows.GET_MODULE_HANDLE_EX_FLAG_UNCHANGED_REFCOUNT, nil, &module); err != nil {
		log.Print(err)
		return
	}
	user := windows.NewLazySystemDLL("user32.dll")
	find := user.NewProc("FindWindowExW")
	metrics := user.NewProc("GetSystemMetrics")
	load := user.NewProc("LoadImageW")
	send := user.NewProc("SendMessageW")
	class, _ := windows.UTF16PtrFromString("GoGPUWindow")
	var hwnd uintptr
	for {
		hwnd, _, _ = find.Call(0, hwnd, uintptr(unsafe.Pointer(class)), 0)
		if hwnd == 0 {
			return
		}
		var pid uint32
		if _, err := windows.GetWindowThreadProcessId(windows.HWND(hwnd), &pid); err == nil && pid == uint32(os.Getpid()) {
			break
		}
	}
	// Older Windows versions may leave the title bar in the system theme.
	dark := int32(1)
	_ = windows.DwmSetWindowAttribute(windows.HWND(hwnd), windows.DWMWA_USE_IMMERSIVE_DARK_MODE, unsafe.Pointer(&dark), uint32(unsafe.Sizeof(dark)))
	const (
		wmSetIcon      = 0x80
		imageIcon      = 1
		lrShared       = 0x8000
		smallIconWidth = 49
		largeIconWidth = 11
	)
	for kind, metric := range []uintptr{smallIconWidth, largeIconWidth} {
		n, _, _ := metrics.Call(metric)
		icon, _, err := load.Call(uintptr(module), 1, imageIcon, n, n, lrShared)
		if icon == 0 {
			log.Print(err)
			continue
		}
		send.Call(hwnd, wmSetIcon, uintptr(kind), icon)
	}
}
