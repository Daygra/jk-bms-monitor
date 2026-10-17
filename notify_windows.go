package main

// Windows notifications (shown bottom-right and kept in the Notification Center):
//  - charge dropped to N% (plus a second, "critical" threshold);
//  - battery charged up to the target percentage;
//  - connection to the BMS lost.
// Each fires once and re-arms after the charge moves 3% back the other way.

import (
	"fmt"
	"unsafe"

	"jkbms/third/xsys/windows"
)

const (
	nifInfo          = 0x10
	niifUser         = 0x4
	niifLargeIcon    = 0x20
	niifRespectQuiet = 0x80
	alertHyst        = 3
)

type alertState struct {
	lowArmed, critArmed, fullArmed bool
	inited                         bool
}

var alerts alertState

func showNotification(title, text string) {
	nid := trayData()
	nid.uFlags = nifInfo
	t, _ := windows.UTF16FromString(title)
	if len(t) > 63 {
		t = append(t[:63], 0)
	}
	b, _ := windows.UTF16FromString(text)
	if len(b) > 255 {
		b = append(b[:255], 0)
	}
	copy(nid.szInfoTitle[:], t)
	copy(nid.szInfo[:], b)
	nid.dwInfoFlags = niifUser | niifLargeIcon | niifRespectQuiet
	nid.hBalloonIcon = trayIcon
	if nid.hBalloonIcon == 0 {
		nid.hBalloonIcon = appIcon
	}
	pShellNotifyIconW.Call(nimModify, uintptr(unsafe.Pointer(&nid)))
}

// checkAlerts runs once a second on the UI thread.
func checkAlerts() {
	s := snapshot()
	if !s.Fresh || s.Data == nil {
		return
	}
	d := s.Data
	soc := d.SOC
	charging := d.Current > idleCurrent
	if !alerts.inited {
		alerts.inited = true
		alerts.lowArmed, alerts.critArmed = true, true
		// don't send "charged" right after startup if the battery is already full
		alerts.fullArmed = soc < cfg.FullPct
	}
	f := forecast(s)
	left := ""
	if f.Mode == "discharge" {
		left = " Осталось " + fmtHours(f.Hours) + "."
	}

	// check the critical threshold first so a sharp drop doesn't send two notifications in a row
	if cfg.NotifyCrit && alerts.critArmed && !charging && soc <= cfg.CritPct {
		alerts.critArmed, alerts.lowArmed = false, false
		showNotification(fmt.Sprintf("Батарея почти разряжена: %d%%", soc),
			"Отключите лишние приборы или включите зарядку."+left)
	} else if cfg.NotifyLow && alerts.lowArmed && !charging && soc <= cfg.LowPct {
		alerts.lowArmed = false
		showNotification(fmt.Sprintf("Заряд батареи %d%%", soc), "Заряд опустился до заданного порога."+left)
	}
	if soc >= cfg.LowPct+alertHyst {
		alerts.lowArmed = true
	}
	if soc >= cfg.CritPct+alertHyst {
		alerts.critArmed = true
	}

	if cfg.NotifyFull && alerts.fullArmed && soc >= cfg.FullPct {
		alerts.fullArmed = false
		title := "Батарея заряжена полностью"
		if cfg.FullPct < 100 {
			title = fmt.Sprintf("Батарея заряжена до %d%%", soc)
		}
		showNotification(title, fmt.Sprintf("%.1f В, %.0f из %.0f А·ч.", d.Voltage, d.RemainAh, d.FullAh))
	}
	if soc <= cfg.FullPct-alertHyst {
		alerts.fullArmed = true
	}
}

func notifyLost() {
	if cfg.NotifyLost {
		showNotification("Нет связи с BMS", "Связь оборвалась и не восстановилась. Откройте программу и нажмите «Подключиться».")
	}
}
