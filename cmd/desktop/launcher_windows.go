//go:build windows

package main

import (
	"context"
	"fmt"
	"sync"
	"syscall"
	"unsafe"

	webview2 "github.com/jchv/go-webview2"
)

const (
	wmDestroy     = 0x0002
	wmClose       = 0x0010
	wmGetMinMax   = 0x0024
	wmNCCalcSize  = 0x0083
	wmNCActivate  = 0x0086
	wmNCLButtonDn = 0x00A1
	wmLButtonUp   = 0x0202

	gwlpWndProc = -4

	swShow     = 5
	swMinimize = 6
	swMaximize = 3
	swRestore  = 9

	defaultWindowDPI                   = 96
	dpiAwarenessContextPerMonitorAwareV2 = ^uintptr(3)
	desktopWindowPropName              = "OHLaoOpsDesktopWindow"

	swpNoSize       = 0x0001
	swpNoMove       = 0x0002
	swpNoZOrder     = 0x0004
	swpNoOwnerZ     = 0x0200
	swpFrameChanged = 0x0020

	htCaption     = 2
	htLeft        = 10
	htRight       = 11
	htTop         = 12
	htTopLeft     = 13
	htTopRight    = 14
	htBottom      = 15
	htBottomLeft  = 16
	htBottomRight = 17

	smCXSizeFrame    = 32
	smCYSizeFrame    = 33
	smCXPaddedBorder = 92

	dwmwaWindowCornerPreference = 33
	dwmwcpRound                 = 2
)

type winRect struct {
	Left, Top, Right, Bottom int32
}

type winPoint struct {
	X, Y int32
}

type winMinMaxInfo struct {
	Reserved     winPoint
	MaxSize      winPoint
	MaxPosition  winPoint
	MinTrackSize winPoint
	MaxTrackSize winPoint
}

type dwmMargins struct {
	CxLeftWidth, CxRightWidth, CyTopHeight, CyBottomHeight int32
}

var (
	user32DLL               = syscall.NewLazyDLL("user32.dll")
	dwmapiDLL               = syscall.NewLazyDLL("dwmapi.dll")
	procSetWindowLongPtr    = user32DLL.NewProc("SetWindowLongPtrW")
	procCallWindowProc      = user32DLL.NewProc("CallWindowProcW")
	procDefWindowProc       = user32DLL.NewProc("DefWindowProcW")
	procSetWindowPos        = user32DLL.NewProc("SetWindowPos")
	procShowWindow          = user32DLL.NewProc("ShowWindow")
	procIsZoomed            = user32DLL.NewProc("IsZoomed")
	procPostMessage         = user32DLL.NewProc("PostMessageW")
	procSendMessage         = user32DLL.NewProc("SendMessageW")
	procReleaseCapture            = user32DLL.NewProc("ReleaseCapture")
	procGetCursorPos              = user32DLL.NewProc("GetCursorPos")
	procGetSystemMetrics          = user32DLL.NewProc("GetSystemMetrics")
	procGetSystemMetricsForDpi    = user32DLL.NewProc("GetSystemMetricsForDpi")
	procGetDpiForWindow           = user32DLL.NewProc("GetDpiForWindow")
	procSetProcessDpiAwarenessCtx = user32DLL.NewProc("SetProcessDpiAwarenessContext")
	procSetProcessDPIAware        = user32DLL.NewProc("SetProcessDPIAware")
	procEnumChildWindows          = user32DLL.NewProc("EnumChildWindows")
	procEnumWindows               = user32DLL.NewProc("EnumWindows")
	procSetPropW                  = user32DLL.NewProc("SetPropW")
	procGetPropW                  = user32DLL.NewProc("GetPropW")
	procRemovePropW               = user32DLL.NewProc("RemovePropW")
	procIsIconic                  = user32DLL.NewProc("IsIconic")
	procSetForegroundWindow       = user32DLL.NewProc("SetForegroundWindow")
	procBringWindowToTop          = user32DLL.NewProc("BringWindowToTop")
	procMessageBoxW               = user32DLL.NewProc("MessageBoxW")
	procDwmSetWindowAttr          = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrame            = dwmapiDLL.NewProc("DwmExtendFrameIntoClientArea")
	framelessOrigProcs            sync.Map
	framelessWndProcCbOnce        sync.Once
	framelessWndProcCbPtr         uintptr
	enumChildReleaseCbOnce        sync.Once
	enumChildReleaseCbPtr         uintptr
	enumDesktopWindowCbOnce       sync.Once
	enumDesktopWindowCbPtr        uintptr
	desktopPropOnce               sync.Once
	desktopPropUTF16              *uint16
)

func runDesktopWindow(ctx context.Context, baseURL, profileDir string, stop func(), serverErrCh <-chan error) {
	enablePerMonitorDPI()
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		DataPath:  profileDir,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  defaultDesktopTitle,
			Width:  1440,
			Height: 920,
			IconId: 1,
			Center: true,
		},
	})
	if w == nil {
		// Fall back smoothly when Microsoft Edge WebView2 Runtime is absent.
		mode := launchChromiumAppWindow(baseURL, profileDir, stop)
		switch mode {
		case windowModeFailed:
			return
		case windowModeFallbackBrowser:
			// Without WebView2 or a dedicated Chromium child process, keep a visible
			// Windows control dialog so the headless windowsgui process cannot
			// remain orphaned silently in the background.
			msgDone := make(chan struct{})
			go func() {
				defer close(msgDone)
				showFallbackBrowserControlDialog(baseURL)
			}()
			select {
			case <-ctx.Done():
			case <-serverErrCh:
			case <-msgDone:
				if stop != nil {
					stop()
				}
			}
			return
		default:
			select {
			case <-ctx.Done():
			case <-serverErrCh:
			}
			return
		}
	}
	defer w.Destroy()

	hwnd := uintptr(w.Window())
	installFramelessFrame(hwnd)

	w.Init("window.__OHLAO_DESKTOP_FRAMELESS__ = true;")

	_ = w.Bind("__opsWindowMinimize", func() {
		procShowWindow.Call(hwnd, swMinimize)
	})
	_ = w.Bind("__opsWindowToggleMaximize", func() bool {
		if isWindowZoomed(hwnd) {
			procShowWindow.Call(hwnd, swRestore)
		} else {
			procShowWindow.Call(hwnd, swMaximize)
		}
		return isWindowZoomed(hwnd)
	})
	_ = w.Bind("__opsWindowIsMaximized", func() bool {
		return isWindowZoomed(hwnd)
	})
	_ = w.Bind("__opsWindowClose", func() {
		procPostMessage.Call(hwnd, wmClose, 0, 0)
	})
	_ = w.Bind("__opsWindowDrag", func() {
		releaseChildMouseCapture(hwnd)
		procPostMessage.Call(hwnd, wmNCLButtonDn, htCaption, cursorPointLParam())
	})
	_ = w.Bind("__opsWindowResize", func(edge string) {
		ht := hitTestForEdge(edge)
		if ht == 0 {
			return
		}
		releaseChildMouseCapture(hwnd)
		procPostMessage.Call(hwnd, wmNCLButtonDn, ht, cursorPointLParam())
	})

	doneCh := make(chan struct{})
	defer close(doneCh)
	go func() {
		select {
		case <-ctx.Done():
			w.Dispatch(func() { w.Terminate() })
		case <-serverErrCh:
			w.Dispatch(func() { w.Terminate() })
		case <-doneCh:
		}
	}()

	w.Navigate(baseURL)
	w.Run()
}

func installFramelessFrame(hwnd uintptr) {
	if hwnd == 0 {
		return
	}
	framelessWndProcCbOnce.Do(func() {
		framelessWndProcCbPtr = syscall.NewCallback(framelessWndProc)
	})

	cornerPref := uint32(dwmwcpRound)
	_, _, _ = procDwmSetWindowAttr.Call(
		hwnd,
		dwmwaWindowCornerPreference,
		uintptr(unsafe.Pointer(&cornerPref)),
		unsafe.Sizeof(cornerPref),
	)
	margins := dwmMargins{CyBottomHeight: 1}
	_, _, _ = procDwmExtendFrame.Call(hwnd, uintptr(unsafe.Pointer(&margins)))

	negIdx := -4 // GWLP_WNDPROC
	orig, _, _ := procSetWindowLongPtr.Call(hwnd, uintptr(negIdx), framelessWndProcCbPtr)
	if orig != 0 {
		framelessOrigProcs.Store(hwnd, orig)
	}
	if prop := desktopWindowPropPtr(); prop != 0 {
		_, _, _ = procSetPropW.Call(hwnd, prop, 1)
	}
	_, _, _ = procSetWindowPos.Call(
		hwnd,
		0, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpNoOwnerZ|swpFrameChanged,
	)
}

func desktopWindowPropPtr() uintptr {
	desktopPropOnce.Do(func() {
		p, err := syscall.UTF16PtrFromString(desktopWindowPropName)
		if err == nil {
			desktopPropUTF16 = p
		}
	})
	return uintptr(unsafe.Pointer(desktopPropUTF16))
}

func showFallbackBrowserControlDialog(baseURL string) {
	const (
		mbOK              = 0x00000000
		mbIconInformation = 0x00000040
	)
	text, err1 := syscall.UTF16PtrFromString(fmt.Sprintf(
		"未检测到 WebView2 与独立 Chromium 窗口，已在默认浏览器打开：\n%s\n\n使用完毕后请点击“确定”退出后台服务。",
		baseURL,
	))
	title, err2 := syscall.UTF16PtrFromString(defaultDesktopTitle)
	if err1 != nil || err2 != nil {
		return
	}
	_, _, _ = procMessageBoxW.Call(0, uintptr(unsafe.Pointer(text)), uintptr(unsafe.Pointer(title)), mbOK|mbIconInformation)
}

func enablePerMonitorDPI() {
	if procSetProcessDpiAwarenessCtx.Find() == nil {
		if ret, _, _ := procSetProcessDpiAwarenessCtx.Call(dpiAwarenessContextPerMonitorAwareV2); ret != 0 {
			return
		}
	}
	if procSetProcessDPIAware.Find() == nil {
		_, _, _ = procSetProcessDPIAware.Call()
	}
}

func windowDPI(hwnd uintptr) uint32 {
	if hwnd != 0 && procGetDpiForWindow.Find() == nil {
		if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi > 0 {
			return uint32(dpi)
		}
	}
	return defaultWindowDPI
}

func systemMetricForWindow(index, hwnd uintptr) int32 {
	if hwnd != 0 && procGetSystemMetricsForDpi.Find() == nil {
		dpi := windowDPI(hwnd)
		v, _, _ := procGetSystemMetricsForDpi.Call(index, uintptr(dpi))
		return int32(v)
	}
	v, _, _ := procGetSystemMetrics.Call(index)
	return int32(v)
}

func enumFindDesktopWindowProc(hwnd, lp uintptr) uintptr {
	prop := desktopWindowPropPtr()
	if prop == 0 {
		return 0
	}
	v, _, _ := procGetPropW.Call(hwnd, prop)
	if v == 1 {
		out := (*uintptr)(lparamPtr(lp))
		if out != nil {
			*out = hwnd
		}
		return 0
	}
	return 1
}

func focusExistingDesktopWindow(_ string) bool {
	if desktopWindowPropPtr() == 0 {
		return false
	}
	enumDesktopWindowCbOnce.Do(func() {
		enumDesktopWindowCbPtr = syscall.NewCallback(enumFindDesktopWindowProc)
	})
	var target uintptr
	_, _, _ = procEnumWindows.Call(enumDesktopWindowCbPtr, uintptr(unsafe.Pointer(&target)))
	if target == 0 {
		return false
	}
	iconic, _, _ := procIsIconic.Call(target)
	if iconic != 0 {
		_, _, _ = procShowWindow.Call(target, swRestore)
	} else {
		_, _, _ = procShowWindow.Call(target, swShow)
	}
	_, _, _ = procBringWindowToTop.Call(target)
	_, _, _ = procSetForegroundWindow.Call(target)
	return true
}

func lparamPtr(lp uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&lp))
}

func framelessWndProc(hwnd, msg, wp, lp uintptr) uintptr {
	origVal, ok := framelessOrigProcs.Load(hwnd)
	var orig uintptr
	if ok {
		orig = origVal.(uintptr)
	}

	switch msg {
	case wmNCCalcSize:
		if wp != 0 && isWindowZoomed(hwnd) {
			pad := systemMetricForWindow(smCXPaddedBorder, hwnd)
			fx := systemMetricForWindow(smCXSizeFrame, hwnd)
			fy := systemMetricForWindow(smCYSizeFrame, hwnd)
			borderX := fx + pad
			borderY := fy + pad
			rc := (*winRect)(lparamPtr(lp))
			rc.Left += borderX
			rc.Top += borderY
			rc.Right -= borderX
			rc.Bottom -= borderY
		}
		return 0
	case wmNCActivate:
		// Pass -1 to DefWindowProcW so inactive state does not repaint a pale native frame.
		ret, _, _ := procDefWindowProc.Call(hwnd, msg, wp, ^uintptr(0))
		return ret
	case wmGetMinMax:
		mmi := (*winMinMaxInfo)(lparamPtr(lp))
		if mmi != nil {
			dpi := int32(windowDPI(hwnd))
			mmi.MinTrackSize.X = (960 * dpi) / defaultWindowDPI
			mmi.MinTrackSize.Y = (640 * dpi) / defaultWindowDPI
		}
		if orig != 0 {
			ret, _, _ := procCallWindowProc.Call(orig, hwnd, msg, wp, lp)
			return ret
		}
		return 0
	case wmDestroy:
		if prop := desktopWindowPropPtr(); prop != 0 {
			_, _, _ = procRemovePropW.Call(hwnd, prop)
		}
		framelessOrigProcs.Delete(hwnd)
	}

	if orig != 0 {
		ret, _, _ := procCallWindowProc.Call(orig, hwnd, msg, wp, lp)
		return ret
	}
	ret, _, _ := procDefWindowProc.Call(hwnd, msg, wp, lp)
	return ret
}

func isWindowZoomed(hwnd uintptr) bool {
	ret, _, _ := procIsZoomed.Call(hwnd)
	return ret != 0
}

func enumChildReleaseProc(child, _ uintptr) uintptr {
	_, _, _ = procSendMessage.Call(child, wmLButtonUp, 0, 0)
	return 1
}

func releaseChildMouseCapture(hwnd uintptr) {
	_, _, _ = procReleaseCapture.Call()
	enumChildReleaseCbOnce.Do(func() {
		enumChildReleaseCbPtr = syscall.NewCallback(enumChildReleaseProc)
	})
	_, _, _ = procEnumChildWindows.Call(hwnd, enumChildReleaseCbPtr, 0)
}

func cursorPointLParam() uintptr {
	var pt winPoint
	_, _, _ = procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	return uintptr((uint32(uint16(pt.Y)) << 16) | uint32(uint16(pt.X)))
}

func hitTestForEdge(edge string) uintptr {
	switch edge {
	case "n":
		return htTop
	case "s":
		return htBottom
	case "w":
		return htLeft
	case "e":
		return htRight
	case "nw":
		return htTopLeft
	case "ne":
		return htTopRight
	case "sw":
		return htBottomLeft
	case "se":
		return htBottomRight
	default:
		return 0
	}
}
