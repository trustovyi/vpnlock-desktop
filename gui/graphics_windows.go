package main

import (
	"runtime"
	"syscall"
	"unsafe"

	"github.com/go-gl/glfw/v3.3/glfw"
)

// Probe the same context as Fyne before it creates its first (tray) window.
// This also works with an application-local Mesa opengl32.dll.
func graphicsReady() bool {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if probeGraphics() {
		return true
	}
	msg, _ := syscall.UTF16PtrFromString("System Kill Switch не может открыть окно. Видеодрайвер не поддерживает нужную версию OpenGL. Обновите драйвер. В UTM используйте Mesa llvmpipe той же архитектуры рядом с vpnlock-app.exe. Не заменяйте файлы Windows. Состояние защиты не изменилось.")
	title, _ := syscall.UTF16PtrFromString("System Kill Switch — графический драйвер")
	syscall.NewLazyDLL("user32.dll").NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(msg)), uintptr(unsafe.Pointer(title)), 0x10010)
	return false
}
func probeGraphics() (ok bool) {
	defer func() {
		if recover() != nil {
			ok = false
		}
	}()
	if glfw.Init() != nil {
		return false
	}
	defer glfw.Terminate()
	glfw.WindowHint(glfw.Visible, glfw.False)
	glfw.WindowHint(glfw.ContextVersionMajor, 2)
	if runtime.GOARCH == "arm64" || runtime.GOARCH == "arm" {
		glfw.WindowHint(glfw.ClientAPI, glfw.OpenGLESAPI)
	} else {
		glfw.WindowHint(glfw.ContextVersionMinor, 1)
	}
	w, err := glfw.CreateWindow(16, 16, "System Kill Switch", nil, nil)
	if err != nil {
		return false
	}
	w.Destroy()
	return true
}
