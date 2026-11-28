package daemon

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// startMinimized runs args in a new classic console window that starts minimized and
// does not take focus. Windows Terminal ignores every minimize request, so this uses conhost.
func startMinimized(dir string, args ...string) error {
	cmdline, err := windows.UTF16PtrFromString(windows.ComposeCommandLine(append([]string{"conhost.exe"}, args...)))
	if err != nil {
		return err
	}
	cwd, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return err
	}
	// SW_MINIMIZE minimizes and activates the next window, so focus stays where the user is.
	// (SW_SHOWMINNOACTIVE still left the console in the foreground in testing.)
	si := &windows.StartupInfo{Flags: windows.STARTF_USESHOWWINDOW, ShowWindow: windows.SW_MINIMIZE}
	si.Cb = uint32(unsafe.Sizeof(*si))
	var pi windows.ProcessInformation
	if err := windows.CreateProcess(nil, cmdline, nil, nil, false, windows.CREATE_NEW_CONSOLE, nil, cwd, si, &pi); err != nil {
		return err
	}
	windows.CloseHandle(pi.Thread)
	windows.CloseHandle(pi.Process)
	return nil
}
