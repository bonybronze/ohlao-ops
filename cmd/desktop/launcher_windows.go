//go:build windows

package main

import (
	"context"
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

	swMinimize = 6
	swMaximize = 3
	swRestore  = 9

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
	procReleaseCapture      = user32DLL.NewProc("ReleaseCapture")
	procGetCursorPos        = user32DLL.NewProc("GetCursorPos")
	procGetSystemMetrics    = user32DLL.NewProc("GetSystemMetrics")
	procEnumChildWindows    = user32DLL.NewProc("EnumChildWindows")
	procDwmSetWindowAttr    = dwmapiDLL.NewProc("DwmSetWindowAttribute")
	procDwmExtendFrame      = dwmapiDLL.NewProc("DwmExtendFrameIntoClientArea")
	framelessOrigProcs      sync.Map
	framelessWndProcCbOnce  sync.Once
	framelessWndProcCbPtr   uintptr
	enumChildReleaseCbOnce  sync.Once
	enumChildReleaseCbPtr   uintptr
)

func runDesktopWindow(ctx context.Context, baseURL, profileDir string, stop func(), serverErrCh <-chan error) {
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
		launchChromiumAppWindow(baseURL, profileDir, stop)
		select {
		case <-ctx.Done():
		case <-serverErrCh:
		}
		return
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
	_, _, _ = procSetWindowPos.Call(
		hwnd,
		0, 0, 0, 0, 0,
		swpNoMove|swpNoSize|swpNoZOrder|swpNoOwnerZ|swpFrameChanged,
	)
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
			pad, _, _ := procGetSystemMetrics.Call(smCXPaddedBorder)
			fx, _, _ := procGetSystemMetrics.Call(smCXSizeFrame)
			fy, _, _ := procGetSystemMetrics.Call(smCYSizeFrame)
			borderX := int32(fx + pad)
			borderY := int32(fy + pad)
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
			mmi.MinTrackSize.X = 960
			mmi.MinTrackSize.Y = 640
		}
		if orig != 0 {
			ret, _, _ := procCallWindowProc.Call(orig, hwnd, msg, wp, lp)
			return ret
		}
		return 0
	case wmDestroy:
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
