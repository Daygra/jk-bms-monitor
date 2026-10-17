# JK BMS Monitor

**English** | [Русский](README.ru.md)

A Windows app that shows the state of a battery with a **JK BMS** right in the system tray and draws history charts. It talks to the BMS over Bluetooth: no wires, no adapters, no phone app.

![Main window](docs/main.png)

> The app interface is in Russian.

## Features

- **Tray icon** showing the charge percentage. The color follows the level: green from 50%, yellow from 20%, red below. Hovering shows the percentage, power and time left.

  ![Hover card](docs/tray-card.png)

- **Main window**:
  - large charge percentage and a forecast: time left on discharge or time to full on charge;
  - voltage, current, power, remaining Ah;
  - every cell as a bar, with the highest and lowest highlighted and the spread in mV;
  - charts for 1 h / 6 h / 24 h / 7 / 30 days: power, charge, voltage, cells, temperature;
  - energy for today and the last 7 days: delivered, charged, average and peak load;
  - BMS state: charge/discharge switches, balancer, temperatures, cycles.
- **Windows notifications** when the charge drops to a set level, reaches a critical level, the battery charges to a set level, or the connection is lost.
- **No background scanning.** One connection attempt at startup and three retries if the link drops; after that the app waits for the "Connect" button.
- **Single exe**, nothing to install.

![Settings](docs/settings.png)

## Download

Get `JKBMSMonitor.exe` from [**Releases**](../../releases) and run it.

Windows SmartScreen may warn about it because the file isn't signed. Click "More info" → "Run anyway".

## Requirements

- Windows 10 or 11.
- Bluetooth 4.0+ (BLE). Almost every laptop has it; a desktop PC may need a USB adapter.
- The main window needs Microsoft Edge WebView2. It's built into Windows 11 and almost always present on Windows 10. If it's missing, the app opens the download page.
- **Disconnect your phone from the BMS.** The BMS accepts only one Bluetooth connection at a time.

No pairing in Windows settings is needed; the app connects by itself.

## Compatibility

Built for **JK-BD6A20S8P, hardware V11.XA, firmware V11.48**. It should work with JK BMS B-series units with hardware V11 or newer (JK02_32S protocol). If the numbers look wrong, run the app with `--debug` and attach `jk_raw.log` to an issue.

## Where data is stored

Everything lives in `%APPDATA%\JKBMSTray\`, i.e. `C:\Users\<name>\AppData\Roaming\JKBMSTray\`:

| What | Where |
|---|---|
| Settings and BMS address | `config.json` |
| Chart history | `history\YYYY-MM-DD.csv`, one file per day, opens in Excel |
| WebView2 runtime data | `webview\` |

History takes about 0.7 MB per day. Old files are deleted automatically (after 30 days by default). You can delete the whole folder; the app will recreate it. Settings have "Open folder" and "Delete all history" buttons.

## BMS password

Not needed. The app only reads data (the "device info" and "cell info" requests) and never changes BMS settings. The password in the JK app only guards settings inside that app; the BMS does not check it when a device connects.

## Command-line flags

| Flag | What it does |
|---|---|
| `--demo` | demo mode without a battery; history goes to a separate `demo\` folder |
| `--debug` | saves raw BMS frames to `jk_raw.log` next to the exe |
| `--address C8:47:8C:12:34:56` | connect to a specific BMS |

## Building from source

Requires Go 1.24+. All libraries are vendored in [`third/`](third), so no network access is needed to build.

```sh
GOOS=windows GOARCH=amd64 go build -trimpath -ldflags "-H windowsgui -s -w" -o JKBMSMonitor.exe .
```

You can build on Windows, Linux or macOS; cgo is not used.

GitHub Actions builds the exe on every push to `main` and publishes it to Releases. The version is `VERSION` (major.minor) plus the commit number: the first commit is `v1.0.0`, the next one `v1.0.1`, and so on. To start 1.1, change `VERSION` to `1.1`.

## Project layout

| File | Contents |
|---|---|
| `jk.go` | JK BLE protocol: commands, frame assembly, cell data parsing |
| `ble_windows.go` | BMS discovery, connection, retries after a drop |
| `core.go` | shared state, runtime forecast (remaining Ah from the BMS ÷ present current) |
| `history.go` | CSV history, chart data, energy statistics |
| `tray_windows.go` | tray icon, hover card, menu |
| `notify_windows.go` | Windows notifications |
| `app_windows.go` | main window (WebView2) and the page API |
| `web/index.html` | main window UI |
| `win32_windows.go` | Win32 API bindings |

## License

MIT, see [LICENSE](LICENSE). Third-party licenses are in [`third/`](third).

Not affiliated with the JK BMS manufacturer (Jikong). Use at your own risk.
