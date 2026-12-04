package main

// Tray icon: charge percentage on the icon. Hover shows a card with the key numbers.
// Click opens the main window. Right-click opens the menu.

import (
	"fmt"
	"strings"
	"syscall"
	"unsafe"

	"jkbms/third/xsys/windows"
)

const (
	ninSelect          = 0x400
	ninKeySelect       = 0x401
	ninPopupOpen       = 0x406
	ninPopupClose      = 0x407
	ninBalloonClick    = 0x405
	wmNotifyLost       = wmApp + 3
	wmContextMenu      = 0x007B
	wmSetIcon          = 0x0080
	nimSetVersion      = 4
	wmOpenMain         = wmApp + 2
	wmPowerBroadcast   = 0x0218
	pbtResumeSuspend   = 0x7
	pbtResumeAutomatic = 0x12
	cmdOpen            = 1
	cmdConnect         = 5
	cmdDisconnect      = 6
	cmdOpenFolder      = 7
	cardClassName      = "JKBMSCard"
	hiddenClassNm      = "JKBMSHidden"
)

var (
	hwndHidden uintptr
	hwndCard   uintptr
	trayAdded  bool
	trayIcon   uintptr
	trayKey    string
	appIcon    uintptr

	fCardBig, fCardTitle, fCardText, fCardSmall uintptr
	cardW, cardH                                int32
)

func socColor(soc int) uint32 {
	switch {
	case soc >= 50:
		return colGreen
	case soc >= 20:
		return colAmber
	}
	return colRed
}

// ------------------------------------------------------------ icon

func iconColor(soc int, ok bool) (r, g, b uint32) {
	switch {
	case !ok:
		return 110, 116, 125
	case soc >= 50:
		return 46, 160, 67
	case soc >= 20:
		return 200, 140, 15
	}
	return 215, 58, 73
}

// makeIcon draws a 32×32 icon: a colored rounded square with text.
func makeIcon(text string, r, g, b uint32, chargeMark bool) uintptr {
	const size = 32
	var bih bitmapInfoHeader
	bih.biSize = uint32(unsafe.Sizeof(bih))
	bih.biWidth, bih.biHeight = size, -size
	bih.biPlanes, bih.biBitCount = 1, 32
	screen, _, _ := pGetDC.Call(0)
	mem, _, _ := pCreateCompatibleDC.Call(screen)
	pReleaseDC.Call(0, screen)
	var bits unsafe.Pointer
	dib, _, _ := pCreateDIBSection.Call(mem, uintptr(unsafe.Pointer(&bih)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	old, _, _ := pSelectObject.Call(mem, dib)
	px := unsafe.Slice((*uint32)(bits), size*size)
	inside := func(x, y int) bool {
		const rad = 7
		cx, cy := x, y
		if x < rad {
			cx = rad
		} else if x > size-1-rad {
			cx = size - 1 - rad
		}
		if y < rad {
			cy = rad
		} else if y > size-1-rad {
			cy = size - 1 - rad
		}
		dx, dy := x-cx, y-cy
		return dx*dx+dy*dy <= rad*rad
	}
	for y := 0; y < size; y++ {
		for x := 0; x < size; x++ {
			if inside(x, y) {
				px[y*size+x] = b | g<<8 | r<<16
			}
		}
	}
	if chargeMark {
		for y := 0; y < 5; y++ {
			for x := 16 - 5 + y; x <= 16+4-y; x++ {
				px[y*size+x] = 0xFFFFFF
			}
		}
	}
	fpx := int32(22)
	if len([]rune(text)) >= 3 {
		fpx = 15
	}
	h, _, _ := pCreateFontW.Call(uintptr(uint32(-fpx)), 0, 0, 0, 700, 0, 0, 0, 1, 0, 0, 4, 0,
		uintptr(unsafe.Pointer(u16p("Segoe UI"))))
	pSetBkMode.Call(mem, 1)
	pSelectObject.Call(mem, h)
	pSetTextColor.Call(mem, uintptr(rgb(255, 255, 255)))
	u, _ := windows.UTF16FromString(text)
	var sz struct{ cx, cy int32 }
	pGetTextExtentPoint32W.Call(mem, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	pTextOutW.Call(mem, uintptr((size-sz.cx)/2), uintptr((size-sz.cy)/2+1), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
	pDeleteObject.Call(h)
	for i := range px { // GDI zeroes alpha under text — make the square opaque again
		if inside(i%size, i/size) {
			px[i] |= 0xFF000000
		} else {
			px[i] = 0
		}
	}
	pSelectObject.Call(mem, old)
	pDeleteDC.Call(mem)
	mask, _, _ := pCreateBitmap.Call(size, size, 1, 1, 0)
	ii := iconInfo{fIcon: 1, hbmMask: mask, hbmColor: dib}
	icon, _, _ := pCreateIconIndirect.Call(uintptr(unsafe.Pointer(&ii)))
	pDeleteObject.Call(mask)
	pDeleteObject.Call(dib)
	return icon
}

// ------------------------------------------------------------ tray

func trayData() notifyIconData {
	nid := notifyIconData{hWnd: hwndHidden, uID: 1}
	nid.cbSize = uint32(unsafe.Sizeof(nid))
	return nid
}

func updateTray() {
	s := snapshot()
	ok := s.Fresh && s.Data != nil
	soc := 0
	f := forecast(s)
	if ok {
		soc = s.Data.SOC
	}
	key := fmt.Sprint(ok, soc, f.Mode)
	nid := trayData()
	nid.uFlags = nifMessage | nifTip | nifIcon // no NIF_SHOWTIP — we show our own card instead of the tooltip
	nid.uCallbackMessage = wmTray
	if key != trayKey || trayIcon == 0 {
		old := trayIcon
		text := "--"
		if ok {
			text = fmt.Sprint(soc)
		}
		r, g, b := iconColor(soc, ok)
		trayIcon = makeIcon(text, r, g, b, ok && f.Mode == "charge")
		trayKey = key
		if old != 0 {
			defer pDestroyIcon.Call(old)
		}
	}
	nid.hIcon = trayIcon
	tip := appName
	if ok {
		tip = fmt.Sprintf("%d%% · %s", soc, f.Text)
	}
	t, _ := windows.UTF16FromString(tip)
	if len(t) > 127 {
		t = append(t[:127], 0)
	}
	copy(nid.szTip[:], t)
	if !trayAdded {
		if r, _, _ := pShellNotifyIconW.Call(nimAdd, uintptr(unsafe.Pointer(&nid))); r != 0 {
			trayAdded = true
			v := trayData()
			v.uVersion = 4
			pShellNotifyIconW.Call(nimSetVersion, uintptr(unsafe.Pointer(&v)))
		}
		return
	}
	if r, _, _ := pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid))); r == 0 {
		trayAdded = false // Explorer restarted — add the icon again
	}
}

func removeTray() {
	nid := trayData()
	pShellNotifyIconW.Call(nimDelete, uintptr(unsafe.Pointer(&nid)))
}

// ------------------------------------------------------------ hover card

type cardLine struct {
	text  string
	font  uintptr
	color uint32
	gap   int32
}

// Hover card shows only the essentials, no secondary details:
// percentage, power (colored, no sign), time left now and time left at the average load.
type card struct {
	big        string
	bigColor   uint32
	line1      string
	line1Color uint32
	lines      []string
	warn       bool // last line is a warning
}

func cardContent() card {
	s := snapshot()
	if s.Data == nil || !s.Fresh {
		return card{big: "--", bigColor: colFG, line1: s.Status, line1Color: colFG}
	}
	d := s.Data
	f := forecast(s)
	c := card{big: fmt.Sprintf("%d%%", d.SOC), bigColor: socColor(d.SOC)}
	switch f.Mode {
	case "charge":
		c.line1, c.line1Color = "▲ "+fmtPower(d), colBlue
		c.lines = append(c.lines, f.Text)
	case "discharge":
		c.line1, c.line1Color = "▼ "+fmtPower(d), colAmber
		c.lines = append(c.lines, f.Text)
	default:
		c.line1, c.line1Color = tr("fc.idle"), colFG
	}
	if f.Mode != "charge" && f.AvgText != "" {
		c.lines = append(c.lines, f.AvgText)
	}
	if d.Warn != "" {
		c.lines = append(c.lines, tr(d.Warn))
		c.warn = true
	}
	return c
}

func signOf(v float64) string {
	switch {
	case v > 0.05:
		return "+"
	case v < -0.05:
		return "−"
	}
	return ""
}

func capitalize(s string) string {
	r := []rune(s)
	if len(r) == 0 {
		return s
	}
	return strings.ToUpper(string(r[0])) + string(r[1:])
}

func wrapText(s string, n int) []string {
	var out []string
	words := strings.Fields(s)
	cur := ""
	for _, w := range words {
		if len([]rune(cur))+len([]rune(w))+1 > n && cur != "" {
			out = append(out, cur)
			cur = w
		} else if cur == "" {
			cur = w
		} else {
			cur += " " + w
		}
	}
	if cur != "" {
		out = append(out, cur)
	}
	return out
}

func lineHeight(f uintptr) int32 {
	switch f {
	case fCardTitle:
		return sc(22)
	case fCardSmall:
		return sc(17)
	}
	return sc(19)
}

func textWidth(hdc uintptr, s string, font uintptr) int32 {
	if s == "" {
		return 0
	}
	pSelectObject.Call(hdc, font)
	u, _ := windows.UTF16FromString(s)
	var sz struct{ cx, cy int32 }
	pGetTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&sz)))
	return sz.cx
}

// cardSize fits the card to its text.
func cardSize(c card) (int32, int32) {
	hdc, _, _ := pGetDC.Call(hwndCard)
	defer pReleaseDC.Call(hwndCard, hdc)
	wBig := textWidth(hdc, c.big, fCardBig)
	wText := textWidth(hdc, c.line1, fCardTitle)
	for _, l := range c.lines {
		if w := textWidth(hdc, l, fCardTitle); w > wText {
			wText = w
		}
	}
	w := sc(16) + wBig + sc(16) + wText + sc(18)
	h := sc(64)
	if n := int32(len(c.lines)) + 1; n > 2 {
		h = sc(24) + n*sc(22)
	}
	return w, h
}

func paintCard(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	var rc rect
	pGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&rc)))
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&rc)), cardBrush)
	pSetBkMode.Call(hdc, 1)
	c := cardContent()
	x := sc(16)
	n := int32(len(c.lines)) + 1
	textH := n * sc(22)
	_, h := cardSize(c)
	w := textOut(hdc, x, (h-sc(46))/2, c.big, fCardBig, c.bigColor)
	sx := x + w + sc(16)
	y := (h - textH) / 2
	textOut(hdc, sx, y, c.line1, fCardTitle, c.line1Color)
	for i, l := range c.lines {
		col := colFG
		if i == len(c.lines)-1 && c.warn {
			col = colRed
		}
		textOut(hdc, sx, y+int32(i+1)*sc(22), l, fCardTitle, col)
	}
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
}

type notifyIconIdentifier struct {
	cbSize   uint32
	hWnd     uintptr
	uID      uint32
	guidItem windows.GUID
}

var pShellNotifyIconGetRect = shell32.NewProc("Shell_NotifyIconGetRect")

// trayIconRect returns the exact on-screen icon rectangle (if Windows provides it).
func trayIconRect() (rect, bool) {
	id := notifyIconIdentifier{hWnd: hwndHidden, uID: 1}
	id.cbSize = uint32(unsafe.Sizeof(id))
	var r rect
	if pShellNotifyIconGetRect.Find() != nil {
		return r, false
	}
	hr, _, _ := pShellNotifyIconGetRect.Call(uintptr(unsafe.Pointer(&id)), uintptr(unsafe.Pointer(&r)))
	return r, hr == 0 && r.right > r.left
}

var anchorPt point // icon coordinates from NIN_POPUPOPEN

// showCard places the card right above the tray icon (or beside it if the taskbar is on the side/top).
func showCard() {
	cardW, cardH = cardSize(cardContent())
	wa := workArea()
	r, ok := trayIconRect()
	if !ok {
		p := anchorPt
		if p.x == 0 && p.y == 0 {
			pGetCursorPos.Call(uintptr(unsafe.Pointer(&p)))
		}
		r = rect{p.x - sc(12), p.y - sc(12), p.x + sc(12), p.y + sc(12)}
	}
	cx, cy := (r.left+r.right)/2, (r.top+r.bottom)/2
	gap := sc(10)
	var x, y int32
	switch {
	case cy >= wa.bottom || r.top >= wa.bottom-sc(4): // taskbar at the bottom (usual case)
		x, y = cx-cardW/2, r.top-cardH-gap
		if r.top > wa.bottom {
			y = wa.bottom - cardH - gap
		}
	case cy <= wa.top: // taskbar at the top
		x, y = cx-cardW/2, wa.top+gap
	case cx <= wa.left: // taskbar on the left
		x, y = wa.left+gap, cy-cardH/2
	case cx >= wa.right: // taskbar on the right
		x, y = wa.right-cardW-gap, cy-cardH/2
	default: // icon is in the hidden-icons overflow
		x, y = cx-cardW/2, r.top-cardH-gap
		if y < wa.top {
			y = r.bottom + gap
		}
	}
	if x+cardW > wa.right-sc(8) {
		x = wa.right - cardW - sc(8)
	}
	if x < wa.left+sc(8) {
		x = wa.left + sc(8)
	}
	if y+cardH > wa.bottom-sc(4) {
		y = wa.bottom - cardH - sc(4)
	}
	if y < wa.top+sc(4) {
		y = wa.top + sc(4)
	}
	pSetWindowPos.Call(hwndCard, ^uintptr(0), uintptr(x), uintptr(y), uintptr(cardW), uintptr(cardH), swpNoActivate|0x40 /*SHOWWINDOW*/)
	pInvalidateRect.Call(hwndCard, 0, 1)
}

func hideCard() { pShowWindow.Call(hwndCard, swHide) }

// ------------------------------------------------------------ menu

func showMenu() {
	hideCard()
	s := snapshot()
	m, _, _ := pCreatePopupMenu.Call()
	add := func(id int, flags uintptr, text string) {
		pAppendMenuW.Call(m, flags, uintptr(id), uintptr(unsafe.Pointer(u16p(text))))
	}
	add(cmdOpen, mfString, tr("m.open"))
	switch s.Phase {
	case PhaseConnected:
		add(cmdDisconnect, mfString, tr("m.disconnect"))
	case PhaseIdle:
		add(cmdConnect, mfString, tr("m.connect"))
	case PhaseRetrying:
		add(0, mfString|1 /*GRAYED*/, s.Status)
		add(cmdConnect, mfString, tr("m.connect"))
		add(cmdDisconnect, mfString, tr("m.disconnect"))
	default:
		add(0, mfString|1 /*GRAYED*/, s.Status)
	}
	pAppendMenuW.Call(m, mfSeparator, 0, 0)
	as := uintptr(mfString)
	if autostartEnabled() {
		as |= mfChecked
	}
	add(cmdAutostart, as, tr("m.autostart"))
	add(cmdOpenFolder, mfString, tr("m.folder"))
	pAppendMenuW.Call(m, mfSeparator, 0, 0)
	add(cmdExit, mfString, tr("m.exit"))
	var pt point
	pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	pSetForegroundWindow.Call(hwndHidden)
	cmd, _, _ := pTrackPopupMenu.Call(m, tpmReturnCmd|tpmRightButton, uintptr(pt.x), uintptr(pt.y), 0, hwndHidden, 0)
	pDestroyMenu.Call(m)
	handleCommand(int(cmd))
}

func handleCommand(cmd int) {
	switch cmd {
	case cmdOpen:
		openMain()
	case cmdConnect:
		requestBLE("connect")
	case cmdDisconnect:
		requestBLE("disconnect")
	case cmdAutostart:
		setAutostart(!autostartEnabled())
	case cmdOpenFolder:
		shellOpen(dataDir)
	case cmdExit:
		quitApp()
	}
}

func quitApp() {
	removeTray()
	pPostQuitMessage.Call(0)
}

// ------------------------------------------------------------ windows and message loop

func hiddenProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case wmTimer:
		updateTray()
		checkAlerts()
		if isVisible(hwndCard) {
			if w, h := cardSize(cardContent()); h != cardH || w != cardW {
				showCard()
			} else {
				pInvalidateRect.Call(hwndCard, 0, 1)
			}
		}
		return 0
	case wmTray:
		switch uint32(lp & 0xFFFF) {
		case ninPopupOpen:
			anchorPt = point{int32(int16(wp & 0xFFFF)), int32(int16((wp >> 16) & 0xFFFF))}
			showCard()
		case ninPopupClose:
			hideCard()
		case ninSelect, ninKeySelect, ninBalloonClick: // not WM_LBUTTONUP: with NOTIFYICON_VERSION_4 the same click sends both
			hideCard()
			openMain()
		case wmContextMenu, wmRButtonUp:
			showMenu()
		}
		return 0
	case wmOpenMain:
		openMain()
		return 0
	case wmNotifyLost:
		notifyLost()
		return 0
	case wmPowerBroadcast:
		if wp == pbtResumeAutomatic || wp == pbtResumeSuspend {
			requestBLE("resume")
		}
		return 1
	}
	if taskbarMsg != 0 && msg == taskbarMsg { // Explorer restarted
		trayAdded, trayKey = false, ""
		updateTray()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func cardProc(hwnd, msg, wp, lp uintptr) uintptr {
	switch uint32(msg) {
	case wmPaint:
		paintCard(hwnd)
		return 0
	case wmLButtonUp:
		hideCard()
		openMain()
		return 0
	}
	r, _, _ := pDefWindowProcW.Call(hwnd, msg, wp, lp)
	return r
}

func findExisting() uintptr {
	h, _, _ := pFindWindowW.Call(uintptr(unsafe.Pointer(u16p(hiddenClassNm))), 0)
	return h
}

func activateExisting(h uintptr) { pPostMessageW.Call(h, wmOpenMain, 0, 0) }

func runUI() {
	pSetProcessDPIAware.Call()
	hInst, _, _ = pGetModuleHandleW.Call(0)
	screen, _, _ := pGetDC.Call(0)
	dpi, _, _ := pGetDeviceCaps.Call(screen, 90)
	pReleaseDC.Call(0, screen)
	if dpi > 0 {
		scale = float64(dpi) / 96
	}
	bgBrush, _, _ = pCreateSolidBrush.Call(uintptr(colBG))
	cardBrush, _, _ = pCreateSolidBrush.Call(uintptr(colCard))
	fCardBig = mkFont(34, true, "Segoe UI")
	fCardTitle = mkFont(16, true, "Segoe UI")
	fCardText = mkFont(13.5, false, "Segoe UI")
	fCardSmall = mkFont(12.5, false, "Segoe UI")
	cardW = sc(320)
	appIcon = makeIcon("JK", 46, 160, 67, false)

	registerClass(hiddenClassNm, syscall.NewCallback(hiddenProc), 0)
	registerClass(cardClassName, syscall.NewCallback(cardProc), 0)
	taskbarMsg, _, _ = pRegisterWindowMessageW.Call(uintptr(unsafe.Pointer(u16p("TaskbarCreated"))))

	hwndHidden, _, _ = pCreateWindowExW.Call(wsExToolWindow, uintptr(unsafe.Pointer(u16p(hiddenClassNm))),
		uintptr(unsafe.Pointer(u16p(appName))), wsPopup, 0, 0, 0, 0, 0, 0, hInst, 0)
	hwndCard, _, _ = pCreateWindowExW.Call(wsExTopmost|wsExToolWindow|wsExNoActivate|wsExLayered,
		uintptr(unsafe.Pointer(u16p(cardClassName))), uintptr(unsafe.Pointer(u16p(appName))),
		wsPopup, 0, 0, uintptr(cardW), uintptr(sc(200)), 0, 0, hInst, 0)
	pSetLayeredWindowAttributes.Call(hwndCard, 0, 248, lwaAlpha)
	round := int32(2)
	pDwmSetWindowAttribute.Call(hwndCard, 33, uintptr(unsafe.Pointer(&round)), 4)

	updateTray()
	pSetTimer.Call(hwndHidden, 1, 1000, 0)

	var m msgT
	for {
		r, _, _ := pGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			break
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		pDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
	removeTray()
}
