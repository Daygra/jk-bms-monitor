package main

// JK BMS Monitor — tray icon (hover to see everything) + a window with charts.
// Single .exe, no installation. Talks to the BMS over Bluetooth LE.
//
// All app data:  %APPDATA%\JKBMSTray\
//   config.json   settings and BMS address
//   history\      chart history, one CSV per day (opens in Excel)
//   webview\      WebView2 runtime data
//
// Command-line flags (optional):
//   --demo              demo without a BMS (data goes to a separate demo\ folder)
//   --debug             write raw frames to jk_raw.log next to the exe
//   --address XX:XX:..  connect to a specific BMS

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"runtime"

	"jkbms/third/xsys/windows"
)

const appName = "JK BMS Monitor"

// appVersion is set at build time: -ldflags "-X main.appVersion=1.0.0"
var appVersion = "dev"

type Config struct {
	Address     string `json:"address"`
	AutoConnect bool   `json:"auto_connect"`
	KeepDays    int    `json:"keep_days"`
	NotifyLow   bool   `json:"notify_low"`
	LowPct      int    `json:"low_pct"`
	NotifyCrit  bool   `json:"notify_crit"`
	CritPct     int    `json:"crit_pct"`
	NotifyFull  bool   `json:"notify_full"`
	FullPct     int    `json:"full_pct"`
	NotifyLost  bool   `json:"notify_lost"`
	Lang        string `json:"lang"`        // auto / ru / en
	AvgMinutes  int    `json:"avg_minutes"` // window for the average-load forecast
	ChartFlip   bool   `json:"chart_flip"`  // power chart: load up, charge down
}

var (
	cfg = Config{AutoConnect: true, KeepDays: 30,
		NotifyLow: true, LowPct: 20, NotifyCrit: true, CritPct: 10,
		NotifyFull: true, FullPct: 100, NotifyLost: true, Lang: "auto", AvgMinutes: 60}
	dataDir string
)

func configPath() string { return filepath.Join(dataDir, "config.json") }

func loadConfig() {
	if b, err := os.ReadFile(configPath()); err == nil {
		json.Unmarshal(b, &cfg)
	}
	if cfg.KeepDays < 0 {
		cfg.KeepDays = 30
	}
	clamp := func(v *int, lo, hi, def int) {
		if *v < lo || *v > hi {
			*v = def
		}
	}
	clamp(&cfg.LowPct, 1, 99, 20)
	clamp(&cfg.CritPct, 1, 99, 10)
	clamp(&cfg.FullPct, 10, 100, 100)
	clamp(&cfg.AvgMinutes, 5, 24*60, 60)
	if cfg.Lang != "ru" && cfg.Lang != "en" {
		cfg.Lang = "auto"
	}
}

func saveConfig() {
	os.MkdirAll(dataDir, 0o755)
	b, _ := json.MarshalIndent(cfg, "", "  ")
	os.WriteFile(configPath(), b, 0o644)
}

func osExecutable() (string, error) { return os.Executable() }

func init() { runtime.LockOSThread() } // Win32 windows live on the main thread

func main() {
	demo := flag.Bool("demo", false, "demo without a BMS")
	debug := flag.Bool("debug", false, "write raw frames to jk_raw.log")
	address := flag.String("address", "", "BMS MAC address")
	flag.Parse()

	base := os.Getenv("APPDATA")
	if base == "" {
		base, _ = os.UserHomeDir()
	}
	dataDir = filepath.Join(base, "JKBMSTray")
	if *demo {
		dataDir = filepath.Join(dataDir, "demo")
	}

	// single instance only
	if _, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr("Local\\JKBMSTrayMutex")); err == windows.ERROR_ALREADY_EXISTS {
		if hwnd := findExisting(); hwnd != 0 {
			activateExisting(hwnd)
		}
		return
	}

	os.MkdirAll(dataDir, 0o755)
	loadConfig()
	history.init()
	if *debug {
		exe, _ := os.Executable()
		if f, err := os.OpenFile(filepath.Join(filepath.Dir(exe), "jk_raw.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err == nil {
			debugLog = f
		}
	}
	if *demo {
		go demoLoop()
	} else {
		go bleLoop(*address, cfg.AutoConnect)
	}
	runUI()
}
