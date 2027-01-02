//go:build windows

package main

import (
	_ "embed"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed tray.ico
var trayIconBytes []byte

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procMessageBoxW            = user32.NewProc("MessageBoxW")
	procGetConsoleWindow       = kernel32.NewProc("GetConsoleWindow")
	procCreateMutexW           = kernel32.NewProc("CreateMutexW")
	procCloseHandle            = kernel32.NewProc("CloseHandle")
	procGetModuleHandleW       = kernel32.NewProc("GetModuleHandleW")
	procRegisterClassExW       = user32.NewProc("RegisterClassExW")
	procCreateWindowExW        = user32.NewProc("CreateWindowExW")
	procDefWindowProcW         = user32.NewProc("DefWindowProcW")
	procGetMessageW            = user32.NewProc("GetMessageW")
	procTranslateMessage       = user32.NewProc("TranslateMessage")
	procDispatchMessageW       = user32.NewProc("DispatchMessageW")
	procPostQuitMessage        = user32.NewProc("PostQuitMessage")
	procDestroyWindow          = user32.NewProc("DestroyWindow")
	procRegisterWindowMessageW = user32.NewProc("RegisterWindowMessageW")
	procLoadImageW             = user32.NewProc("LoadImageW")
	procDestroyIcon            = user32.NewProc("DestroyIcon")
	procGetCursorPos           = user32.NewProc("GetCursorPos")
	procSetForegroundWindow    = user32.NewProc("SetForegroundWindow")
	procCreatePopupMenu        = user32.NewProc("CreatePopupMenu")
	procAppendMenuW            = user32.NewProc("AppendMenuW")
	procTrackPopupMenu         = user32.NewProc("TrackPopupMenu")
	procDestroyMenu            = user32.NewProc("DestroyMenu")
	procPostMessageW           = user32.NewProc("PostMessageW")
	procGetSystemMetrics       = user32.NewProc("GetSystemMetrics")
	procShellNotifyIconW       = shell32.NewProc("Shell_NotifyIconW")

	// 保持单实例互斥量句柄有效直到进程退出
	singleMutexHandle uintptr
)

const (
	trayCallbackMsg = 0x8000 + 1 // WM_APP + 1
	menuIDOpen      = 1001
	menuIDExit      = 1002

	trayNIMAdd    = 0
	trayNIMModify = 1
	trayNIMDelete = 2

	trayNIFMessage = 0x00000001
	trayNIFIcon    = 0x00000002
	trayNIFTip     = 0x00000004

	wmLButtonDblClk = 0x0203
	wmRButtonUp     = 0x0205

	mfString    = 0x00000000
	mfSeparator = 0x00000800

	tpmRightButton = 0x0002
	tpmReturnCmd   = 0x0100

	imageIcon      = 1
	lrLoadFromFile = 0x0010

	smCxSmIcon = 49
	smCySmIcon = 50

	mbOK        = 0x00000000
	mbIconError = 0x00000010
	mbIconInfo  = 0x00000040
)

type wndClassExW struct {
	cbSize        uint32
	style         uint32
	lpfnWndProc   uintptr
	cbClsExtra    int32
	cbWndExtra    int32
	hInstance     uintptr
	hIcon         uintptr
	hCursor       uintptr
	hbrBackground uintptr
	lpszMenuName  *uint16
	lpszClassName *uint16
	hIconSm       uintptr
}

type msgW struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      struct{ x, y int32 }
}

type point struct {
	x, y int32
}

type notifyIconData struct {
	cbSize           uint32
	hWnd             uintptr
	uID              uint32
	uFlags           uint32
	uCallbackMessage uint32
	hIcon            uintptr
	szTip            [128]uint16
	dwState          uint32
	dwStateMask      uint32
	szInfo           [256]uint16
	uVersion         uint32
	szInfoTitle      [64]uint16
	dwInfoFlags      uint32
	guidItem         [16]byte
	hBalloonIcon     uintptr
}

var (
	trayHwnd   uintptr
	trayURL    string
	trayIcon   uintptr
	taskbarMsg uint32
)

func copyUTF16(dst []uint16, s string) {
	src := syscall.StringToUTF16(s)
	n := len(src)
	if n > len(dst) {
		n = len(dst)
	}
	copy(dst[:n], src[:n])
	if n == len(dst) {
		dst[len(dst)-1] = 0
	}
}

func messageBox(title, text string, flags uint32) {
	t, err1 := syscall.UTF16PtrFromString(title)
	b, err2 := syscall.UTF16PtrFromString(text)
	if err1 != nil || err2 != nil {
		return
	}
	procMessageBoxW.Call(0, uintptr(unsafe.Pointer(b)), uintptr(unsafe.Pointer(t)), uintptr(flags))
	runtime.KeepAlive(t)
	runtime.KeepAlive(b)
}

func consoleAttached() bool {
	h, _, _ := procGetConsoleWindow.Call()
	return h != 0
}

func logOutput(logFile *os.File) io.Writer {
	if consoleAttached() {
		if logFile != nil {
			return io.MultiWriter(os.Stdout, logFile)
		}
		return os.Stdout
	}
	if logFile != nil {
		return logFile
	}
	return io.Discard
}

func showError(msg string) {
	messageBox("台州市中职Python技能测试程序", msg, mbOK|mbIconError)
}

func notifyUser(title, msg string) {
	if consoleAttached() {
		fmt.Printf("%s\n%s\n", title, msg)
		return
	}
	messageBox(title, msg, mbOK|mbIconInfo)
}

// activateExistingInstance 创建命名互斥量；若已有实例在运行，则打开其管理台并返回 true。
func activateExistingInstance(dataDir string) bool {
	name, err := syscall.UTF16PtrFromString("Local\\tzpython_tray_single_instance")
	if err != nil {
		return false
	}
	h, _, e := procCreateMutexW.Call(0, 0, uintptr(unsafe.Pointer(name)))
	runtime.KeepAlive(name)
	if h == 0 {
		return false
	}
	if e == syscall.Errno(183) { // ERROR_ALREADY_EXISTS
		procCloseHandle.Call(h)
		portPath := filepath.Join(dataDir, "runtime_port.txt")
		for i := 0; i < 30; i++ {
			raw, rerr := os.ReadFile(portPath)
			if rerr == nil {
				port := strings.TrimSpace(string(raw))
				if port != "" {
					addr := "127.0.0.1:" + port
					if conn, derr := net.DialTimeout("tcp", addr, 200*time.Millisecond); derr == nil {
						conn.Close()
						openBrowser("http://" + addr + "/admin")
						return true
					}
				}
			}
			time.Sleep(100 * time.Millisecond)
		}
		messageBox("台州市中职Python技能测试程序",
			"程序已在后台运行。\n请在任务栏右下角托盘图标上右键，选择“打开管理台”。", mbOK|mbIconInfo)
		return true
	}
	singleMutexHandle = h
	return false
}

func addTrayIcon(hwnd uintptr) {
	nid := notifyIconData{
		cbSize:           uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:             hwnd,
		uID:              1,
		uFlags:           trayNIFMessage | trayNIFIcon | trayNIFTip,
		uCallbackMessage: trayCallbackMsg,
		hIcon:            trayIcon,
	}
	copyUTF16(nid.szTip[:], "台州市中职Python技能测试程序（右键菜单）")
	procShellNotifyIconW.Call(trayNIMAdd, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
}

func removeTrayIcon(hwnd uintptr) {
	nid := notifyIconData{
		cbSize: uint32(unsafe.Sizeof(notifyIconData{})),
		hWnd:   hwnd,
		uID:    1,
	}
	procShellNotifyIconW.Call(trayNIMDelete, uintptr(unsafe.Pointer(&nid)))
	runtime.KeepAlive(&nid)
}

func showTrayMenu(hwnd uintptr) {
	hmenu, _, _ := procCreatePopupMenu.Call()
	if hmenu == 0 {
		return
	}
	openText, _ := syscall.UTF16PtrFromString("打开管理台")
	exitText, _ := syscall.UTF16PtrFromString("退出")
	procAppendMenuW.Call(hmenu, mfString, menuIDOpen, uintptr(unsafe.Pointer(openText)))
	procAppendMenuW.Call(hmenu, mfSeparator, 0, 0)
	procAppendMenuW.Call(hmenu, mfString, menuIDExit, uintptr(unsafe.Pointer(exitText)))
	runtime.KeepAlive(openText)
	runtime.KeepAlive(exitText)

	var pt point
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procSetForegroundWindow.Call(hwnd)
	cmd, _, _ := procTrackPopupMenu.Call(hmenu,
		tpmReturnCmd|tpmRightButton, uintptr(pt.x), uintptr(pt.y), 0, hwnd, 0)
	procDestroyMenu.Call(hmenu)
	// 关闭菜单后发一个空消息，避免菜单残留（MSDN 推荐的托盘菜单写法）
	procPostMessageW.Call(hwnd, 0, 0, 0)

	switch cmd {
	case menuIDOpen:
		if trayURL != "" {
			go openBrowser(trayURL)
		}
	case menuIDExit:
		procPostQuitMessage.Call(0)
	}
}

func wndProc(hwnd, msg, wParam, lParam uintptr) uintptr {
	if uint32(msg) == trayCallbackMsg {
		switch lParam {
		case wmLButtonDblClk:
			if trayURL != "" {
				go openBrowser(trayURL)
			}
		case wmRButtonUp:
			showTrayMenu(hwnd)
		}
		return 0
	}
	if taskbarMsg != 0 && uint32(msg) == taskbarMsg {
		addTrayIcon(hwnd)
		return 0
	}
	r, _, _ := procDefWindowProcW.Call(hwnd, msg, wParam, lParam)
	return r
}

func runTray(adminURL, dataDir string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	trayURL = adminURL

	// 释放内嵌图标到数据目录，用 LoadImageW 加载（Win7 兼容）
	iconPath := filepath.Join(dataDir, "tray.ico")
	if err := os.WriteFile(iconPath, trayIconBytes, 0o644); err != nil {
		return fmt.Errorf("写入托盘图标失败: %w", err)
	}
	iconFile, err := syscall.UTF16PtrFromString(iconPath)
	if err != nil {
		return err
	}
	cx, _, _ := procGetSystemMetrics.Call(smCxSmIcon)
	cy, _, _ := procGetSystemMetrics.Call(smCySmIcon)
	if cx == 0 {
		cx = 16
	}
	if cy == 0 {
		cy = 16
	}
	hIcon, _, e := procLoadImageW.Call(0, uintptr(unsafe.Pointer(iconFile)), imageIcon, cx, cy, lrLoadFromFile)
	runtime.KeepAlive(iconFile)
	if hIcon == 0 {
		return fmt.Errorf("加载托盘图标失败: %v", e)
	}
	trayIcon = hIcon
	defer procDestroyIcon.Call(hIcon)

	className, err := syscall.UTF16PtrFromString("TzPythonTrayWindow")
	if err != nil {
		return err
	}
	windowTitle, _ := syscall.UTF16PtrFromString("tzpython-tray")
	hInst, _, _ := procGetModuleHandleW.Call(0)
	wc := wndClassExW{
		cbSize:        uint32(unsafe.Sizeof(wndClassExW{})),
		lpfnWndProc:   syscall.NewCallback(wndProc),
		hInstance:     hInst,
		lpszClassName: className,
	}
	atom, _, e := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	runtime.KeepAlive(className)
	if atom == 0 {
		return fmt.Errorf("注册窗口类失败: %v", e)
	}
	hwnd, _, e := procCreateWindowExW.Call(0,
		uintptr(unsafe.Pointer(className)), uintptr(unsafe.Pointer(windowTitle)),
		0, 0, 0, 0, 0, 0, 0, hInst, 0)
	runtime.KeepAlive(windowTitle)
	if hwnd == 0 {
		return fmt.Errorf("创建托盘窗口失败: %v", e)
	}
	trayHwnd = hwnd

	tb, _ := syscall.UTF16PtrFromString("TaskbarCreated")
	tbMsg, _, _ := procRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(tb)))
	taskbarMsg = uint32(tbMsg)
	runtime.KeepAlive(tb)

	addTrayIcon(hwnd)
	defer func() {
		removeTrayIcon(hwnd)
		procDestroyWindow.Call(hwnd)
	}()

	return runTrayMessageLoop()
}

func runTrayMessageLoop() error {
	// LazyProc.Call 在找不到入口时会 panic，先显式解析以便返回托盘错误。
	if err := procGetMessageW.Find(); err != nil {
		return fmt.Errorf("加载 GetMessageW 失败: %w", err)
	}
	var msg msgW
	for {
		r, _, err := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		switch int32(r) {
		case -1:
			return fmt.Errorf("读取托盘消息失败: %w", err)
		case 0: // WM_QUIT
			return nil
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

func waitForExit(adminURL, dataDir string) {
	if err := runTray(adminURL, dataDir); err != nil {
		log.Printf("托盘错误: %v", err)
		showError("托盘错误: " + err.Error() + "\n程序仍在后台运行，可在任务管理器中结束。")
		select {}
	}
}
