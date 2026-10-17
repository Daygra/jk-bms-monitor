package main

// Main window: UI on the built-in Edge engine (WebView2) — charts, cells, stats, settings.

import (
	_ "embed"
	"os"
	"path/filepath"
	"time"
	"unsafe"

	"jkbms/third/webview2"
)

//go:embed web/index.html
var indexHTML string

var mainView webview2.WebView

func mainHwnd() uintptr {
	if mainView == nil {
		return 0
	}
	return uintptr(mainView.Window())
}

func openMain() {
	if h := mainHwnd(); h != 0 {
		pShowWindow.Call(h, 9) // SW_RESTORE
		pShowWindow.Call(h, swShow)
		pSetForegroundWindow.Call(h)
		mainView.Eval("window.onShown && window.onShown()")
		return
	}
	os.Setenv("WEBVIEW2_DEFAULT_BACKGROUND_COLOR", "FF16181D") // no white flash on open
	// fit the window to the screen: at most 88% width and 90% height of the work area
	wa := workArea()
	winW, winH := sc(1240), sc(860)
	if mw := (wa.right - wa.left) * 88 / 100; winW > mw {
		winW = mw
	}
	if mh := (wa.bottom - wa.top) * 90 / 100; winH > mh {
		winH = mh
	}
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		AutoFocus: true,
		DataPath:  filepath.Join(dataDir, "webview"),
		WindowOptions: webview2.WindowOptions{
			Title: appName, Width: uint(winW), Height: uint(winH), Center: true,
		},
	})
	if w == nil {
		messageBox("Не удалось открыть окно: в системе нет компонента Microsoft Edge WebView2.\n\n" +
			"Он бесплатный и ставится за минуту — сейчас откроется страница загрузки.\n" +
			"Иконка в трее при этом работает и без него.")
		shellOpen("https://go.microsoft.com/fwlink/p/?LinkId=2124703")
		return
	}
	mainView = w
	h := mainHwnd()
	dark := int32(1)
	pDwmSetWindowAttribute.Call(h, 20, uintptr(unsafe.Pointer(&dark)), 4)
	pSendMessageW.Call(h, wmSetIcon, 0, appIcon)
	pSendMessageW.Call(h, wmSetIcon, 1, appIcon)
	minW, minH := sc(720), sc(520)
	if minW > winW {
		minW = winW
	}
	if minH > winH {
		minH = winH
	}
	w.SetSize(int(minW), int(minH), webview2.HintMin)
	bindAPI(w)
	w.SetHtml(indexHTML)
}

// ------------------------------------------------------------ page API

func bindAPI(w webview2.WebView) {
	w.Bind("apiState", apiState)
	w.Bind("apiHistory", func(period string) Series {
		d := map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}[period]
		if d == 0 {
			d = 6 * time.Hour
		}
		return history.series(d, 600)
	})
	w.Bind("apiStats", func() map[string]Stats {
		now := time.Now()
		return map[string]Stats{
			"today": history.stats(startOfDay(now)),
			"week":  history.stats(startOfDay(now).AddDate(0, 0, -6)),
		}
	})
	w.Bind("apiConnect", func() { requestBLE("connect") })
	w.Bind("apiDisconnect", func() { requestBLE("disconnect") })
	w.Bind("apiScan", func() { requestBLE("scan") })
	w.Bind("apiSelectDevice", func(addr string) {
		cfg.Address = addr
		saveConfig()
		s := snapshot()
		if s.Phase == PhaseConnected {
			requestBLE("disconnect")
		}
		requestBLE("connect")
	})
	w.Bind("apiSetAutoConnect", func(on bool) { cfg.AutoConnect = on; saveConfig() })
	w.Bind("apiSetKeepDays", func(n int) {
		cfg.KeepDays = n
		saveConfig()
		go history.prune()
	})
	w.Bind("apiSetAutostart", func(on bool) { setAutostart(on) })
	w.Bind("apiOpenFolder", func() { shellOpen(dataDir) })
	w.Bind("apiClearHistory", func() { history.clear() })
	w.Bind("apiSetNotify", func(n notifySettings) {
		cfg.NotifyLow, cfg.NotifyCrit, cfg.NotifyFull, cfg.NotifyLost = n.Low, n.Crit, n.Full, n.Lost
		if n.LowPct >= 1 && n.LowPct <= 99 {
			cfg.LowPct = n.LowPct
		}
		if n.CritPct >= 1 && n.CritPct <= 99 {
			cfg.CritPct = n.CritPct
		}
		if n.FullPct >= 10 && n.FullPct <= 100 {
			cfg.FullPct = n.FullPct
		}
		saveConfig()
		alerts.inited = false // re-arm with the new thresholds
	})
	w.Bind("apiTestNotify", func() {
		showNotification("Проверка уведомлений", "Так будут выглядеть уведомления о заряде батареи.")
	})
}

type notifySettings struct {
	Low     bool `json:"low"`
	LowPct  int  `json:"low_pct"`
	Crit    bool `json:"crit"`
	CritPct int  `json:"crit_pct"`
	Full    bool `json:"full"`
	FullPct int  `json:"full_pct"`
	Lost    bool `json:"lost"`
}

type apiData struct {
	SOC         int       `json:"soc"`
	Voltage     float64   `json:"voltage"`
	Current     float64   `json:"current"`
	Power       float64   `json:"power"`
	RemainAh    float64   `json:"remain_ah"`
	FullAh      float64   `json:"full_ah"`
	Cells       []float64 `json:"cells"`
	Avg         float64   `json:"avg"`
	Delta       float64   `json:"delta"`
	T1          float64   `json:"t1"`
	T2          float64   `json:"t2"`
	Mos         float64   `json:"mos"`
	Balancing   int       `json:"balancing"`
	BalCurrent  float64   `json:"bal_current"`
	Cycles      uint32    `json:"cycles"`
	SOH         int       `json:"soh"`
	ChargeOn    bool      `json:"charge_on"`
	DischargeOn bool      `json:"discharge_on"`
	BalanceOn   bool      `json:"balance_on"`
	Warn        string    `json:"warn"`
}

func apiState() map[string]interface{} {
	s := snapshot()
	state.mu.Lock()
	scanning, found := state.Scanning, append([]FoundDevice{}, state.ScanResults...)
	state.mu.Unlock()
	out := map[string]interface{}{
		"phase":      s.Phase,
		"status":     s.Status,
		"error":      s.LastError,
		"fresh":      s.Fresh,
		"age":        time.Since(s.Updated).Seconds(),
		"forecast":   forecast(s),
		"scanning":   scanning,
		"found":      found,
		"crc_errors": s.CRCErrors,
		"data_dir":   dataDir,
		"version":    appVersion,
		"history_mb": history.sizeMB(),
		"settings": map[string]interface{}{
			"auto_connect": cfg.AutoConnect,
			"keep_days":    cfg.KeepDays,
			"autostart":    autostartEnabled(),
			"address":      cfg.Address,
			"notify": notifySettings{cfg.NotifyLow, cfg.LowPct, cfg.NotifyCrit, cfg.CritPct,
				cfg.NotifyFull, cfg.FullPct, cfg.NotifyLost},
		},
	}
	if s.Device != nil {
		out["device"] = map[string]string{"vendor": s.Device.Vendor, "hw": s.Device.HW, "sw": s.Device.SW, "serial": s.Device.Serial}
	}
	if d := s.Data; d != nil {
		out["data"] = apiData{d.SOC, d.Voltage, d.Current, d.Power, d.RemainAh, d.FullAh, d.Cells, d.Avg, d.Delta,
			d.T1, d.T2, d.MosTemp, d.Balancing, d.BalCurrent, d.Cycles, d.SOH, d.ChargeOn, d.DischargeOn, d.BalanceOn, d.Warn}
	}
	return out
}
