# Third-party libraries

Copies of open-source libraries are vendored here so the project builds offline, without `go get`.
Import paths were rewritten to `jkbms/third/...`. Each library's license sits next to its code.

| Folder | Upstream | License |
|---|---|---|
| `bluetooth` | [tinygo-org/bluetooth](https://github.com/tinygo-org/bluetooth) | BSD-3-Clause |
| `winrt` | [saltosystems/winrt-go](https://github.com/saltosystems/winrt-go) | MIT |
| `ole` | [go-ole/go-ole](https://github.com/go-ole/go-ole) | MIT |
| `webview2` | [jchv/go-webview2](https://github.com/jchv/go-webview2) | MIT |
| `winloader` | [jchv/go-winloader](https://github.com/jchv/go-winloader) | ISC |
| `xsys` | [golang/sys](https://github.com/golang/sys) | BSD-3-Clause |

## Changes to `webview2/webview.go`

Marked with a `jkbms:` comment.

1. Closing the window only hides it; the app keeps running in the tray.
2. `Dispatch` runs immediately when called on the UI thread, because the app uses its own message loop instead of `Run()`.
