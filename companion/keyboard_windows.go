package main

import (
	"log"
	"os"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

var user32 = windows.NewLazySystemDLL("user32.dll")

// lendKeyboard returns the keyboard to the app that had it before the
// circle, unless someone moved to the circle with the keyboard or a screen
// reader. Windows puts a shown or clicked window in front, and the circle
// again when the list closes, but people go on typing in their app. It runs
// before the companion has a window, on the main thread: Windows reports the
// app in front to the thread that asked.
func (s *shell) lendKeyboard() {
	var appInFront atomic.Uintptr
	giveBack := func() {
		if !s.bubbleRests() {
			return
		}
		if app := appInFront.Load(); onScreenNow(app) {
			w32.SetForegroundWindow(app)
		}
	}
	ownInFront := false
	followWindowInFront(func(window w32.HWND) {
		_, process := w32.GetWindowThreadProcessId(window)
		fromOwn := ownInFront
		ownInFront = process == os.Getpid()
		switch {
		case !ownInFront:
			appInFront.Store(window)
		case window == w32.HWND(s.bubble.NativeWindow()) && (fromOwn || pointerOver(window)):
			go giveBack()
		}
	})
	s.bubble.OnWindowEvent(events.Windows.WindowShow, func(*application.WindowEvent) { giveBack() })
}

// followWindowInFront tells the window in front now, and each next one.
func followWindowInFront(tell func(window w32.HWND)) {
	const windowCameToFront = 0x0003 // EVENT_SYSTEM_FOREGROUND
	if window := w32.GetForegroundWindow(); window != 0 {
		tell(window)
	}
	hearWindows(windowCameToFront, tell)
}

// hearWindows tells the window of each event of this kind, in any program.
func hearWindows(event uintptr, tell func(window w32.HWND)) {
	heard := windows.NewCallback(func(_, _, window, _, _, _, _ uintptr) uintptr {
		if window != 0 {
			tell(window)
		}
		return 0
	})
	if hook, _, err := user32.NewProc("SetWinEventHook").Call(event, event, 0, heard, 0, 0, 0); hook == 0 {
		log.Printf("follow windows, event %#x: %v", event, err)
	}
}

// keepKeysInCircle returns the keyboard to the circle's page when the window
// inside its web view took it. A screen reader that moves to the circle from
// another app hands the keyboard to that window, and no key reaches the page.
// Call it on the main thread.
func (s *shell) keepKeysInCircle() {
	const tookKeyboard = 0x8005 // EVENT_OBJECT_FOCUS
	inFront := func() bool { return w32.GetForegroundWindow() == w32.HWND(s.bubble.NativeWindow()) }
	hearWindows(tookKeyboard, func(window w32.HWND) {
		// The page reports its own moves under this window too.
		if !inFront() || w32.GetClassName(window) != "Chrome_RenderWidgetHostHWND" || windowThread(window).focus != window {
			return
		}
		go application.InvokeAsync(func() {
			// The person may be back in their app by now.
			if inFront() {
				s.bubble.Focus()
			}
		})
	})
}

// keepTabInPage sends Tab on to the other end of the page when it leaves the
// last control. Wails hands the keyboard to the bare window then, where every
// key but the next Tab is lost.
func keepTabInPage(window application.Window) {
	window.OnWindowEvent(events.Windows.WindowSetFocus, func(*application.WindowEvent) {
		if bare := w32.HWND(window.NativeWindow()); windowThread(bare).focus == bare {
			w32.PostMessage(bare, w32.WM_KEYDOWN, w32.VK_TAB, 0)
		}
	})
}

// frontIsInside tells whether the front window is part of window. While a
// screen reader moves to a button, Windows briefly names the window inside the
// web view as the front one.
func frontIsInside(window w32.HWND) bool {
	const outermost = 2 // GA_ROOT
	root, _, _ := user32.NewProc("GetAncestor").Call(w32.GetForegroundWindow(), outermost)
	return root != 0 && root == window
}

// bubbleRests waits until the circle or another window stays in front, and
// tells whether it is the circle. A circle in use does not rest: a click
// still has to open the list, a drag or the menu to end.
func (s *shell) bubbleRests() bool {
	const look, looks = 60 * time.Millisecond, 3
	bubble := w32.HWND(s.bubble.NativeWindow())
	inFront := false
	for same := 0; same < looks; same++ {
		time.Sleep(look)
		was := inFront
		inFront = w32.GetForegroundWindow() == bubble
		inUse := inFront && (s.panel.IsVisible() || mouseButtonDown() || inMoveOrMenu(bubble))
		if inFront != was || inUse {
			same = -1
		}
	}
	return inFront
}

// onScreenNow is false for a window that closed or was minimized since, and
// for the Start menu and its like, which Windows only cloaks.
func onScreenNow(window w32.HWND) bool {
	var cloaked uint32
	w32.DwmGetWindowAttribute(window, w32.DWMWA_CLOAKED, unsafe.Pointer(&cloaked), unsafe.Sizeof(cloaked))
	minimized, _, _ := user32.NewProc("IsIconic").Call(window)
	return w32.IsWindowVisible(window) && minimized == 0 && cloaked == 0
}

func pointerOver(window w32.HWND) bool {
	x, y, known := w32.GetCursorPos()
	at := w32.GetWindowRect(window)
	return known && x >= int(at.Left) && x < int(at.Right) && y >= int(at.Top) && y < int(at.Bottom)
}

func mouseButtonDown() bool {
	const down = 0x8000
	return (w32.GetAsyncKeyState(w32.VK_LBUTTON)|w32.GetAsyncKeyState(w32.VK_RBUTTON))&down != 0
}

func inMoveOrMenu(window w32.HWND) bool {
	const inMove, inMenu, inPopupMenu = 0x2, 0x4, 0x10 // GUI_INMOVESIZE, GUI_INMENUMODE, GUI_POPUPMENUMODE
	return windowThread(window).flags&(inMove|inMenu|inPopupMenu) != 0
}

// threadWindows is what Windows calls GUITHREADINFO.
type threadWindows struct {
	size, flags                               uint32
	active, focus, capture, menu, move, caret w32.HWND
	caretPlace                                w32.RECT
}

// windowThread tells what the thread of window does, all zero when Windows does not say.
func windowThread(window w32.HWND) threadWindows {
	info := threadWindows{size: uint32(unsafe.Sizeof(threadWindows{}))}
	thread, _ := w32.GetWindowThreadProcessId(window)
	if known, _, _ := user32.NewProc("GetGUIThreadInfo").Call(thread, uintptr(unsafe.Pointer(&info))); known == 0 {
		return threadWindows{}
	}
	return info
}
