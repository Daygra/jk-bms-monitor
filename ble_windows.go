package main

// Bluetooth: connect to the BMS only on request.
//  - one attempt at startup (if "Connect on startup" is enabled);
//  - 3 retries when the link drops, then wait for the "Connect" button;
//  - no endless background scanning.

import (
	"fmt"
	"math"
	"math/rand"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"jkbms/third/bluetooth"
)

var (
	serviceUUID = bluetooth.New16BitUUID(0xFFE0)
	charUUID    = bluetooth.New16BitUUID(0xFFE1)
	debugLog    *os.File
	debugMu     sync.Mutex

	bleCmd = make(chan string, 8) // "connect", "disconnect", "scan"
)

const dropRetries = 3

func requestBLE(cmd string) {
	select {
	case bleCmd <- cmd:
	default:
	}
}

func onFrame(frame []byte) {
	kind := frame[4]
	if debugLog != nil {
		debugMu.Lock()
		fmt.Fprintf(debugLog, "%s type=%02X %x\n", time.Now().Format("15:04:05"), kind, frame)
		debugMu.Unlock()
	}
	switch kind {
	case 0x02:
		pushData(parseCellInfo(frame))
	case 0x03:
		info := parseDeviceInfo(frame)
		state.mu.Lock()
		state.Device = &info
		state.mu.Unlock()
	}
}

// findBMS: saved address, else a name starting with "JK", else any device with service FFE0.
func findBMS(adapter *bluetooth.Adapter, saved string, timeout time.Duration) (bluetooth.Address, string, bool) {
	var (
		found    bluetooth.Address
		name     string
		ok       bool
		fallback *bluetooth.ScanResult
		mu       sync.Mutex
	)
	timer := time.AfterFunc(timeout, func() { adapter.StopScan() })
	defer timer.Stop()
	err := adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
		mu.Lock()
		defer mu.Unlock()
		if ok {
			return
		}
		addr := r.Address.String()
		ln := r.LocalName()
		if (saved != "" && strings.EqualFold(addr, saved)) ||
			(saved == "" && strings.HasPrefix(strings.ToUpper(ln), "JK")) {
			found, name, ok = r.Address, ln, true
			a.StopScan()
			return
		}
		if saved == "" && fallback == nil && r.HasServiceUUID(serviceUUID) {
			c := r
			fallback = &c
		}
	})
	if err != nil {
		setError("Ошибка Bluetooth: " + err.Error())
	}
	mu.Lock()
	defer mu.Unlock()
	if !ok && fallback != nil {
		return fallback.Address, fallback.LocalName(), true
	}
	return found, name, ok
}

// scanList lists nearby devices for the picker in settings.
func scanList(adapter *bluetooth.Adapter) {
	state.mu.Lock()
	state.Scanning = true
	state.ScanResults = nil
	state.mu.Unlock()
	seen := map[string]FoundDevice{}
	var mu sync.Mutex
	timer := time.AfterFunc(8*time.Second, func() { adapter.StopScan() })
	adapter.Scan(func(a *bluetooth.Adapter, r bluetooth.ScanResult) {
		mu.Lock()
		defer mu.Unlock()
		addr := r.Address.String()
		d := seen[addr]
		d.Address, d.RSSI = addr, int(r.RSSI)
		if n := r.LocalName(); n != "" {
			d.Name = n
		}
		seen[addr] = d
	})
	timer.Stop()
	var list []FoundDevice
	for _, d := range seen {
		if d.Name == "" {
			continue // unnamed ones are phones, watches, etc.
		}
		list = append(list, d)
	}
	sort.Slice(list, func(i, j int) bool {
		ji, jj := strings.HasPrefix(strings.ToUpper(list[i].Name), "JK"), strings.HasPrefix(strings.ToUpper(list[j].Name), "JK")
		if ji != jj {
			return ji
		}
		return list[i].RSSI > list[j].RSSI
	})
	state.mu.Lock()
	state.Scanning = false
	state.ScanResults = list
	state.mu.Unlock()
}

func bleLoop(forced string, autoconnect bool) {
	runtime.LockOSThread()
	adapter := bluetooth.DefaultAdapter
	if err := adapter.Enable(); err != nil {
		setPhase(PhaseIdle, "Bluetooth недоступен")
		setError(err.Error())
		return
	}
	if autoconnect {
		bleCmd <- "connect"
	}
	for cmd := range bleCmd {
		switch cmd {
		case "scan":
			scanList(adapter)
		case "connect":
			connectFlow(adapter, forced)
		}
	}
}

// connectFlow: one attempt; up to 3 retries after a drop; then wait for the button.
func connectFlow(adapter *bluetooth.Adapter, forced string) {
	retry := 0
	for {
		saved := forced
		if saved == "" {
			saved = cfg.Address
		}
		if retry == 0 {
			setPhase(PhaseScanning, "Ищу BMS…")
		} else {
			setPhase(PhaseRetrying, fmt.Sprintf("Связь оборвалась, попытка %d из %d…", retry, dropRetries))
		}
		addr, name, ok := findBMS(adapter, saved, 15*time.Second)
		if !ok && saved != "" && forced == "" && retry == 0 {
			addr, name, ok = findBMS(adapter, "", 10*time.Second) // maybe it's a different BMS
		}
		if !ok {
			if retry == 0 || retry >= dropRetries {
				setPhase(PhaseIdle, "Не подключено")
				setError("BMS не найдена. Проверьте, что телефон отключён от BMS, и нажмите «Подключиться».")
				return
			}
			retry++
			time.Sleep(3 * time.Second)
			continue
		}
		if cfg.Address != addr.String() {
			cfg.Address = addr.String()
			saveConfig()
		}
		if name == "" {
			name = addr.String()
		}
		setPhase(PhaseConnecting, "Подключаюсь к "+name+"…")
		result := runSession(adapter, addr)
		switch result {
		case "user":
			setPhase(PhaseIdle, "Отключено")
			return
		case "failed":
			if retry == 0 || retry >= dropRetries {
				setPhase(PhaseIdle, "Не подключено")
				return
			}
			retry++
		case "dropped":
			if retry >= dropRetries {
				setPhase(PhaseIdle, "Не подключено")
				setError("Связь с BMS потеряна. Нажмите «Подключиться», когда будете рядом.")
				pPostMessageW.Call(hwndHidden, wmNotifyLost, 0, 0)
				return
			}
			retry++
		}
		time.Sleep(3 * time.Second)
	}
}

// runSession returns "user" (user disconnected), "dropped" (link lost) or "failed" (could not connect).
func runSession(adapter *bluetooth.Adapter, addr bluetooth.Address) string {
	dev, err := adapter.Connect(addr, bluetooth.ConnectionParams{ConnectionTimeout: bluetooth.NewDuration(20 * time.Second)})
	if err != nil {
		setError("Не удалось подключиться: " + err.Error())
		return "failed"
	}
	defer dev.Disconnect()

	svcs, err := dev.DiscoverServices([]bluetooth.UUID{serviceUUID})
	if err != nil || len(svcs) == 0 {
		setError("Это устройство не похоже на JK BMS (нет сервиса FFE0)")
		return "failed"
	}
	chars, err := svcs[0].DiscoverCharacteristics([]bluetooth.UUID{charUUID})
	if err != nil || len(chars) == 0 {
		setError("Нет характеристики FFE1")
		return "failed"
	}
	ch := chars[0]
	asm := &assembler{onFrame: onFrame}
	var feedMu sync.Mutex
	if err := ch.EnableNotifications(func(buf []byte) {
		feedMu.Lock()
		asm.feed(append([]byte{}, buf...))
		feedMu.Unlock()
	}); err != nil {
		setError("Не удалось включить уведомления: " + err.Error())
		return "failed"
	}
	write := func(c byte) {
		if _, err := ch.WriteWithoutResponse(buildCommand(c)); err != nil {
			ch.Write(buildCommand(c))
		}
	}
	setPhase(PhaseConnected, "Подключено")
	write(cmdDeviceInfo)
	time.Sleep(600 * time.Millisecond)
	write(cmdCellInfo)
	lastReq := time.Now()
	start := time.Now()

	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	for {
		select {
		case cmd := <-bleCmd:
			if cmd == "disconnect" {
				return "user"
			}
			// ignore "connect" while connected; skip "scan" so the link isn't disturbed
		case <-tick.C:
			if c, err := dev.Connected(); err == nil && !c {
				return "dropped"
			}
			state.mu.Lock()
			last := state.Updated
			state.mu.Unlock()
			if last.Before(start) {
				last = start
			}
			if time.Since(last) > 10*time.Second && time.Since(lastReq) > 10*time.Second {
				write(cmdCellInfo)
				lastReq = time.Now()
			}
			if time.Since(last) > 40*time.Second {
				return "dropped" // no data for too long
			}
		}
	}
}

func demoLoop() {
	setPhase(PhaseConnected, "ДЕМО-режим")
	state.mu.Lock()
	state.Device = &DeviceInfo{Vendor: "JK_BD6A20S8P", HW: "V11.XA", SW: "V11.48", Serial: "40329391166000"}
	state.mu.Unlock()
	soc := 78.0
	t0 := time.Now()
	for {
		phase := time.Since(t0).Seconds() / 40
		cur := 14*math.Sin(phase) - 5 + (rand.Float64()-0.5)*2
		soc = math.Min(100, math.Max(1, soc+cur/100/36))
		cells := make([]float64, 16)
		sum, hi, lo, hiI, loI := 0.0, 0.0, 9.0, 0, 0
		for i := range cells {
			cells[i] = 3.26 + soc/1200 + (rand.Float64()-0.5)*0.01 + float64(i%3)*0.002
			sum += cells[i]
			if cells[i] > hi {
				hi, hiI = cells[i], i
			}
			if cells[i] < lo {
				lo, loI = cells[i], i
			}
		}
		d := CellData{Cells: cells, Avg: sum / 16, Delta: hi - lo, MaxIdx: hiI + 1, MinIdx: loI + 1,
			MosTemp: 31.5 + rand.Float64(), Voltage: sum, Current: cur, Power: sum * cur, T1: 24.1, T2: 24.6,
			SOC: int(soc), RemainAh: 2.8 * soc, FullAh: 280, Cycles: 41, SOH: 100,
			ChargeOn: true, DischargeOn: true, BalanceOn: true}
		pushData(d)
		time.Sleep(time.Second)
	}
}
