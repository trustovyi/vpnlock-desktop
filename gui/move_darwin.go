//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework CoreFoundation -framework AppKit
#import <AppKit/AppKit.h>
#include <CoreFoundation/CoreFoundation.h>
#include <dlfcn.h>
#include <limits.h>
#include <stdbool.h>
#include <stdlib.h>
#include <string.h>

typedef Boolean (*vl_is_translocated_fn)(CFURLRef, bool *, CFErrorRef *);
typedef CFURLRef (*vl_original_fn)(CFURLRef, CFErrorRef *);

// Исходный путь приложения, запущенного через App Translocation (как в LetsMove:
// функции Security.framework без заголовков). NULL — не транслоцировано или не узнать.
static char *vl_original_path(const char *path) {
	void *h = dlopen("/System/Library/Frameworks/Security.framework/Security", RTLD_LAZY);
	if (!h) return NULL;
	vl_is_translocated_fn is_tr = (vl_is_translocated_fn)dlsym(h, "SecTranslocateIsTranslocatedURL");
	vl_original_fn original = (vl_original_fn)dlsym(h, "SecTranslocateCreateOriginalPathForURL");
	char *res = NULL;
	if (is_tr && original) {
		CFURLRef url = CFURLCreateFromFileSystemRepresentation(NULL, (const UInt8 *)path, (CFIndex)strlen(path), true);
		if (url) {
			bool tr = false;
			if (is_tr(url, &tr, NULL) && tr) {
				CFURLRef o = original(url, NULL);
				if (o) {
					char buf[PATH_MAX];
					if (CFURLGetFileSystemRepresentation(o, true, (UInt8 *)buf, sizeof buf)) res = strdup(buf);
					CFRelease(o);
				}
			}
			CFRelease(url);
		}
	}
	dlclose(h);
	return res;
}

static NSString *vl_str(const char *s) { return [NSString stringWithUTF8String:s]; }

static void vl_on_main(dispatch_block_t b) {
	if ([NSThread isMainThread]) b(); else dispatch_sync(dispatch_get_main_queue(), b);
}

// Системный диалог, как в LetsMove: NSAlert со значком приложения, две кнопки.
// cancel == NULL — одна кнопка «ОК». Возвращает 1, если нажата первая кнопка.
static int vl_alert(const char *title, const char *info, const char *ok, const char *cancel) {
	__block int res = 0;
	vl_on_main(^{
		@autoreleasepool {
			[NSApplication sharedApplication];
			[NSApp activateIgnoringOtherApps:YES];
			NSAlert *a = [[NSAlert alloc] init];
			a.messageText = vl_str(title);
			a.informativeText = vl_str(info);
			[a addButtonWithTitle:vl_str(ok)];
			if (cancel) {
				NSButton *no = [a addButtonWithTitle:vl_str(cancel)];
				no.keyEquivalent = @"\033";
			}
			res = [a runModal] == NSAlertFirstButtonReturn;
		}
	});
	return res;
}
*/
import "C"

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"
)

// currentBundle — .app, из которого запущено окно, и его исходное место
// (при App Translocation — настоящее, а не временное).
func currentBundle() (bundle, origin string, ok bool) {
	exe, err := os.Executable()
	if err != nil {
		return "", "", false
	}
	if s, err := filepath.EvalSymlinks(exe); err == nil {
		exe = s
	}
	if bundle, ok = appBundle(exe); !ok {
		return "", "", false
	}
	origin = bundle
	cs := C.CString(bundle)
	defer C.free(unsafe.Pointer(cs))
	if p := C.vl_original_path(cs); p != nil {
		origin = C.GoString(p)
		C.free(unsafe.Pointer(p))
	}
	return bundle, origin, true
}

// mustMove — окно из .app вне /Applications: службы там не ставятся.
func mustMove() bool {
	bundle, _, ok := currentBundle()
	return ok && !inApplications(bundle)
}

func moveTarget() string {
	_, origin, _ := currentBundle()
	return applicationsTarget(origin)
}

// moveAndRelaunch копирует приложение в /Applications (с паролем, если папка не
// записываема), запускает фоновый перезапуск из новой копии; окно затем выходит.
func moveAndRelaunch() error {
	bundle, origin, ok := currentBundle()
	if !ok {
		return fmt.Errorf("приложение запущено не из .app")
	}
	dst := applicationsTarget(origin)
	if syscall.Access("/Applications", 2 /* W_OK */) == nil {
		if out, err := exec.Command("/bin/sh", "-c", moveScript, "sh", bundle, dst).CombinedOutput(); err != nil {
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
		}
	} else {
		out, err := runElevatedPrompt("System Kill Switch переносит себя в папку «Программы».", "/bin/sh", "-c", moveScript, "sh", bundle, dst)
		if err != nil {
			if isCancel(err, out) {
				return errMoveCancelled
			}
			return fmt.Errorf("%v: %s", err, strings.TrimSpace(out))
		}
	}
	cmd := exec.Command("/bin/sh", "-c", relaunchScript, "sh", strconv.Itoa(os.Getpid()), dst, diskImageVolume(origin))
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	return cmd.Start()
}

// AppKit требует главный поток: main() должна стартовать на нём (Fyne тоже это делает).
func init() { runtime.LockOSThread() }

func nativeAlert(title, info, ok, cancel string) bool {
	ct, ci, co := C.CString(title), C.CString(info), C.CString(ok)
	defer C.free(unsafe.Pointer(ct))
	defer C.free(unsafe.Pointer(ci))
	defer C.free(unsafe.Pointer(co))
	var cc *C.char
	if cancel != "" {
		cc = C.CString(cancel)
		defer C.free(unsafe.Pointer(cc))
	}
	return C.vl_alert(ct, ci, co, cc) == 1
}
