package main

// Win32 API bindings, structs and small helpers.

import (
	"unsafe"

	"jkbms/third/xsys/windows"
	"jkbms/third/xsys/windows/registry"
)

var (
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")
	dwmapi   = windows.NewLazySystemDLL("dwmapi.dll")

	pRegisterClassExW           = user32.NewProc("RegisterClassExW")
	pCreateWindowExW            = user32.NewProc("CreateWindowExW")
	pDefWindowProcW             = user32.NewProc("DefWindowProcW")
	pGetMessageW                = user32.NewProc("GetMessageW")
	pTranslateMessage           = user32.NewProc("TranslateMessage")
	pDispatchMessageW           = user32.NewProc("DispatchMessageW")
	pPostQuitMessage            = user32.NewProc("PostQuitMessage")
	pShowWindow                 = user32.NewProc("ShowWindow")
	pSetWindowPos               = user32.NewProc("SetWindowPos")
	pInvalidateRect             = user32.NewProc("InvalidateRect")
	pBeginPaint                 = user32.NewProc("BeginPaint")
	pEndPaint                   = user32.NewProc("EndPaint")
	pGetClientRect              = user32.NewProc("GetClientRect")
	pGetWindowRect              = user32.NewProc("GetWindowRect")
	pSetTimer                   = user32.NewProc("SetTimer")
	pLoadCursorW                = user32.NewProc("LoadCursorW")
	pCreatePopupMenu            = user32.NewProc("CreatePopupMenu")
	pAppendMenuW                = user32.NewProc("AppendMenuW")
	pTrackPopupMenu             = user32.NewProc("TrackPopupMenu")
	pDestroyMenu                = user32.NewProc("DestroyMenu")
	pSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	pGetCursorPos               = user32.NewProc("GetCursorPos")
	pSystemParametersInfoW      = user32.NewProc("SystemParametersInfoW")
	pSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	pCreateIconIndirect         = user32.NewProc("CreateIconIndirect")
	pDestroyIcon                = user32.NewProc("DestroyIcon")
	pGetDC                      = user32.NewProc("GetDC")
	pReleaseDC                  = user32.NewProc("ReleaseDC")
	pIsWindowVisible            = user32.NewProc("IsWindowVisible")
	pRegisterWindowMessageW     = user32.NewProc("RegisterWindowMessageW")
	pMessageBoxW                = user32.NewProc("MessageBoxW")
	pSetProcessDPIAware         = user32.NewProc("SetProcessDPIAware")
	pDrawTextW                  = user32.NewProc("DrawTextW")
	pFillRect                   = user32.NewProc("FillRect")

	pCreateFontW           = gdi32.NewProc("CreateFontW")
	pSelectObject          = gdi32.NewProc("SelectObject")
	pDeleteObject          = gdi32.NewProc("DeleteObject")
	pSetTextColor          = gdi32.NewProc("SetTextColor")
	pSetBkMode             = gdi32.NewProc("SetBkMode")
	pTextOutW              = gdi32.NewProc("TextOutW")
	pGetTextExtentPoint32W = gdi32.NewProc("GetTextExtentPoint32W")
	pCreateSolidBrush      = gdi32.NewProc("CreateSolidBrush")
	pCreateCompatibleDC    = gdi32.NewProc("CreateCompatibleDC")
	pDeleteDC              = gdi32.NewProc("DeleteDC")
	pCreateDIBSection      = gdi32.NewProc("CreateDIBSection")
	pCreateBitmap          = gdi32.NewProc("CreateBitmap")
	pGetDeviceCaps         = gdi32.NewProc("GetDeviceCaps")
	pShellNotifyIconW      = shell32.NewProc("Shell_NotifyIconW")
	pGetModuleHandleW      = kernel32.NewProc("GetModuleHandleW")
	pDwmSetWindowAttribute = dwmapi.NewProc("DwmSetWindowAttribute")
)

const (
	wsPopup           = 0x80000000
	wsOverlappedWin   = 0x00CF0000
	wsExTopmost       = 0x00000008
	wsExToolWindow    = 0x00000080
	wsExLayered       = 0x00080000
	wsExNoActivate    = 0x08000000
	wmDestroy         = 0x0002
	wmClose           = 0x0010
	wmPaint           = 0x000F
	wmTimer           = 0x0113
	wmCommand         = 0x0111
	wmNCHitTest       = 0x0084
	wmNCLButtonDblClk = 0x00A3
	wmNCRButtonUp     = 0x00A5
	wmExitSizeMove    = 0x0232
	wmLButtonUp       = 0x0202
	wmLButtonDblClk   = 0x0203
	wmRButtonUp       = 0x0205
	wmApp             = 0x8000
	wmTray            = wmApp + 1
	htCaption         = 2
	swHide            = 0
	swShowNA          = 8
	swShow            = 5
	nimAdd            = 0
	nimModify         = 1
	nimDelete         = 2
	nifMessage        = 1
	nifIcon           = 2
	nifTip            = 4
	nifShowTip        = 0x80
	mfString          = 0
	mfChecked         = 8
	mfSeparator       = 0x800
	tpmReturnCmd      = 0x100
	tpmRightButton    = 2
	swpNoSize         = 1
	swpNoMove         = 2
	swpNoActivate     = 0x10
	lwaAlpha          = 2
	dtLeft            = 0
	dtNoPrefix        = 0x800
	csDblClks         = 8

	cmdDetails   = 1
	cmdToggle    = 2
	cmdAutostart = 3
	cmdResetPos  = 4
	cmdExit      = 9
)

type wndClassEx struct {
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

type point struct{ x, y int32 }
type rect struct{ left, top, right, bottom int32 }

type msgT struct {
	hwnd    uintptr
	message uint32
	wParam  uintptr
	lParam  uintptr
	time    uint32
	pt      point
	private uint32
}

type paintStruct struct {
	hdc         uintptr
	fErase      int32
	rcPaint     rect
	fRestore    int32
	fIncUpdate  int32
	rgbReserved [32]byte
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
	guidItem         windows.GUID
	hBalloonIcon     uintptr
}

type bitmapInfoHeader struct {
	biSize          uint32
	biWidth         int32
	biHeight        int32
	biPlanes        uint16
	biBitCount      uint16
	biCompression   uint32
	biSizeImage     uint32
	biXPelsPerMeter int32
	biYPelsPerMeter int32
	biClrUsed       uint32
	biClrImportant  uint32
}

type iconInfo struct {
	fIcon    int32
	xHotspot uint32
	yHotspot uint32
	hbmMask  uintptr
	hbmColor uintptr
}

func u16p(s string) *uint16     { p, _ := windows.UTF16PtrFromString(s); return p }
func rgb(r, g, b uint32) uint32 { return r | g<<8 | b<<16 }

var (
	colBG    = rgb(0x16, 0x18, 0x1d)
	colCard  = rgb(0x1f, 0x22, 0x29)
	colLine  = rgb(0x2c, 0x30, 0x39)
	colFG    = rgb(0xf2, 0xf2, 0xf2)
	colDim   = rgb(0x9a, 0xa0, 0xa6)
	colGreen = rgb(0x3f, 0xb9, 0x50)
	colAmber = rgb(0xd2, 0x99, 0x22)
	colRed   = rgb(0xf8, 0x51, 0x49)
	colBlue  = rgb(0x58, 0xa6, 0xff)
)

var (
	hInst      uintptr
	bgBrush    uintptr
	cardBrush  uintptr
	scale      = 1.0
	taskbarMsg uintptr
)

func sc(v float64) int32 { return int32(v*scale + 0.5) }

func mkFont(px float64, bold bool, face string) uintptr {
	w := uintptr(400)
	if bold {
		w = 700
	}
	h, _, _ := pCreateFontW.Call(uintptr(uint32(-sc(px))), 0, 0, 0, w, 0, 0, 0,
		1 /*DEFAULT_CHARSET*/, 0, 0, 5 /*CLEARTYPE*/, 0, uintptr(unsafe.Pointer(u16p(face))))
	return h
}

func textOut(hdc uintptr, x, y int32, s string, font uintptr, color uint32) int32 {
	pSelectObject.Call(hdc, font)
	pSetTextColor.Call(hdc, uintptr(color))
	u, _ := windows.UTF16FromString(s)
	n := len(u) - 1
	pTextOutW.Call(hdc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(&u[0])), uintptr(n))
	var sz struct{ cx, cy int32 }
	pGetTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(n), uintptr(unsafe.Pointer(&sz)))
	return sz.cx
}

var (
	pFindWindowW   = user32.NewProc("FindWindowW")
	pPostMessageW  = user32.NewProc("PostMessageW")
	pSendMessageW  = user32.NewProc("SendMessageW")
	pShellExecuteW = shell32.NewProc("ShellExecuteW")
	pDestroyWindow = user32.NewProc("DestroyWindow")
)

func isVisible(h uintptr) bool { r, _, _ := pIsWindowVisible.Call(h); return r != 0 }

func workArea() rect {
	var r rect
	pSystemParametersInfoW.Call(0x0030, 0, uintptr(unsafe.Pointer(&r)), 0)
	return r
}

func registerClass(name string, proc uintptr, style uint32) {
	cur, _, _ := pLoadCursorW.Call(0, 32512)
	wc := wndClassEx{style: style, lpfnWndProc: proc, hInstance: hInst, hCursor: cur,
		hbrBackground: bgBrush, lpszClassName: u16p(name)}
	wc.cbSize = uint32(unsafe.Sizeof(wc))
	pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}

func messageBox(text string) {
	pMessageBoxW.Call(0, uintptr(unsafe.Pointer(u16p(text))), uintptr(unsafe.Pointer(u16p(appName))), 0x40)
}

func shellOpen(path string) {
	pShellExecuteW.Call(0, uintptr(unsafe.Pointer(u16p("open"))), uintptr(unsafe.Pointer(u16p(path))), 0, 0, 1)
}

// ------------------------------------------------------------ autostart

const runKey = `Software\Microsoft\Windows\CurrentVersion\Run`

func autostartEnabled() bool {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	_, _, err = k.GetStringValue(appName)
	return err == nil
}

func setAutostart(on bool) {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return
	}
	defer k.Close()
	if on {
		exe, _ := osExecutable()
		k.SetStringValue(appName, `"`+exe+`"`)
	} else {
		k.DeleteValue(appName)
	}
}
