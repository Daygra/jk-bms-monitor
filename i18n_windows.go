package main

// UI strings in Russian and English. The language follows the "lang" setting:
// "auto" (Windows display language), "ru" or "en".

import (
	"fmt"
	"math"
)

var strs = map[string][2]string{ // [ru, en]
	"st.idle":         {"Не подключено", "Not connected"},
	"st.disconnected": {"Отключено", "Disconnected"},
	"st.scanning":     {"Ищу BMS…", "Looking for the BMS…"},
	"st.connecting":   {"Подключаюсь к %s…", "Connecting to %s…"},
	"st.connected":    {"Подключено", "Connected"},
	"st.retry":        {"Нет связи. Следующая попытка в %s", "No connection. Next attempt at %s"},
	"st.retrying":     {"Связь оборвалась, переподключаюсь…", "Connection lost, reconnecting…"},
	"st.nobt":         {"Bluetooth недоступен", "Bluetooth is unavailable"},
	"st.demo":         {"ДЕМО-режим", "DEMO mode"},

	"err.bt":        {"Ошибка Bluetooth: %s", "Bluetooth error: %s"},
	"err.notfound":  {"BMS не найдена. Проверьте, что телефон отключён от BMS, и нажмите «Подключиться».", "BMS not found. Make sure your phone is disconnected from the BMS, then click Connect."},
	"err.connect":   {"Не удалось подключиться: %s", "Could not connect: %s"},
	"err.nosvc":     {"Это устройство не похоже на JK BMS (нет сервиса FFE0)", "This device doesn't look like a JK BMS (no FFE0 service)"},
	"err.nochar":    {"Нет характеристики FFE1", "No FFE1 characteristic"},
	"err.notify":    {"Не удалось включить уведомления: %s", "Could not enable notifications: %s"},
	"warn.mismatch": {"Данные не сходятся — запустите с --debug", "Data doesn't add up — run with --debug"},
	"warn.soc":      {"Странный SOC — запустите с --debug", "Odd SOC value — run with --debug"},

	"fc.left":   {"Осталось %s", "%s left"},
	"fc.full":   {"До полного %s", "Full in %s"},
	"fc.avg":    {"В среднем %s", "On average %s"},
	"fc.idle":   {"Ожидание", "Idle"},
	"fc.nodata": {"нет данных", "no data"},
	"h.min":     {"%d мин", "%d min"},
	"h.hmin":    {"%d ч %02d мин", "%d h %02d min"},
	"h.over":    {"больше 99 ч", "over 99 h"},

	"pw.load":   {"Потребление %s", "Load %s"},
	"pw.charge": {"Заряд %s", "Charging %s"},
	"w":         {"%.0f Вт", "%.0f W"},

	"m.open":       {"Открыть", "Open"},
	"m.connect":    {"Подключиться к BMS", "Connect to BMS"},
	"m.disconnect": {"Отключиться от BMS", "Disconnect from BMS"},
	"m.autostart":  {"Запускать вместе с Windows", "Start with Windows"},
	"m.folder":     {"Открыть папку с историей", "Open history folder"},
	"m.exit":       {"Выход", "Exit"},

	"n.crit.t":   {"Батарея почти разряжена: %d%%", "Battery almost empty: %d%%"},
	"n.crit.b":   {"Отключите лишние приборы или включите зарядку.", "Turn off non-essential loads or start charging."},
	"n.low.t":    {"Заряд батареи %d%%", "Battery at %d%%"},
	"n.low.b":    {"Заряд опустился до заданного порога.", "Charge dropped to your threshold."},
	"n.left":     {" Осталось %s.", " %s left."},
	"n.full.t":   {"Батарея заряжена полностью", "Battery fully charged"},
	"n.fullp.t":  {"Батарея заряжена до %d%%", "Battery charged to %d%%"},
	"n.full.b":   {"%.1f В, %.0f из %.0f А·ч.", "%.1f V, %.0f of %.0f Ah."},
	"n.lost.t":   {"Нет связи с BMS", "No connection to the BMS"},
	"n.lost.b":   {"Связь не восстановилась за 5 минут. Программа продолжит попытки раз в 15–30 минут.", "Couldn't reconnect for 5 minutes. The app will keep trying every 15–30 minutes."},
	"n.test.t":   {"Проверка уведомлений", "Test notification"},
	"n.test.b":   {"Так будут выглядеть уведомления о заряде батареи.", "Battery notifications will look like this."},
	"wv.missing": {"Не удалось открыть окно: в системе нет компонента Microsoft Edge WebView2.\n\nОн бесплатный и ставится за минуту — сейчас откроется страница загрузки.\nИконка в трее при этом работает и без него.", "Can't open the window: Microsoft Edge WebView2 is not installed.\n\nIt's free and takes a minute to install — the download page will open now.\nThe tray icon works without it."},
}

// sprintf through a variable: format strings come from the table, not literals
var sprintf = fmt.Sprintf

var pGetUserDefaultUILanguage = kernel32.NewProc("GetUserDefaultUILanguage")

// lang returns 0 for Russian, 1 for English.
func lang() int {
	switch cfg.Lang {
	case "ru":
		return 0
	case "en":
		return 1
	}
	if r, _, _ := pGetUserDefaultUILanguage.Call(); r != 0 {
		switch r & 0x3FF { // primary language
		case 0x19, 0x22, 0x23: // Russian, Ukrainian, Belarusian
			return 0
		}
	}
	return 1
}

func langCode() string {
	if lang() == 0 {
		return "ru"
	}
	return "en"
}

func tr(key string, args ...interface{}) string {
	s, ok := strs[key]
	if !ok {
		if len(args) > 0 {
			return sprintf(key, args...)
		}
		return key
	}
	f := s[lang()]
	if len(args) == 0 {
		return f
	}
	return sprintf(f, args...)
}

func fmtHours(h float64) string {
	if h <= 0 || math.IsInf(h, 0) || math.IsNaN(h) {
		return "—"
	}
	if h > 99 {
		return tr("h.over")
	}
	m := int(math.Round(h * 60))
	if m >= 60 {
		return tr("h.hmin", m/60, m%60)
	}
	return tr("h.min", m)
}

// fmtPower writes power without a sign: "Потребление 304 Вт" / "Заряд 1100 Вт".
func fmtPower(d *CellData) string {
	w := tr("w", math.Abs(d.Power))
	switch {
	case d.Current < -idleCurrent:
		return tr("pw.load", w)
	case d.Current > idleCurrent:
		return tr("pw.charge", w)
	}
	return tr("fc.idle")
}
