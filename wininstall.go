package main

import (
	"os"
	"path/filepath"
	"strings"
)

// cleanWinPath normalizes a Windows path for case-insensitive comparison.
func cleanWinPath(p string) string {
	p = strings.TrimSpace(p)
	if p == "" {
		return ""
	}
	p = strings.ReplaceAll(p, "/", `\`)
	for strings.Contains(p, `\\`) && !strings.HasPrefix(p, `\\`) {
		p = strings.ReplaceAll(p, `\\`, `\`)
	}
	for len(p) > 3 && strings.HasSuffix(p, `\`) {
		p = strings.TrimSuffix(p, `\`)
	}
	return p
}

func sameWinPath(a, b string) bool {
	ca, cb := cleanWinPath(a), cleanWinPath(b)
	return ca != "" && cb != "" && strings.EqualFold(ca, cb)
}

func winJoin(dir, name string) string {
	dir = cleanWinPath(dir)
	if dir == "" {
		return name
	}
	if strings.HasSuffix(dir, `\`) {
		return dir + name
	}
	return dir + `\` + name
}

func winBase(p string) string {
	p = cleanWinPath(p)
	if p == "" {
		return ""
	}
	if i := strings.LastIndexByte(p, '\\'); i >= 0 {
		return p[i+1:]
	}
	return p
}

func isInWinProgramDir(exe, progDir string) bool {
	if progDir == "" {
		return false
	}
	return sameWinPath(exe, winJoin(progDir, "vpnlock.exe"))
}

func isRegularFile(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode().IsRegular()
}

// isWinBundleDir reports whether dir holds both GUI bundle binaries as regular files.
func isWinBundleDir(dir string) bool {
	if dir == "" {
		return false
	}
	return isRegularFile(filepath.Join(dir, "vpnlock.exe")) &&
		isRegularFile(filepath.Join(dir, "vpnlock-app.exe"))
}

// isPortableWinBundle reports whether exe is vpnlock.exe from an unpacked Windows
// ZIP bundle located outside C:\Program Files\vpnlock (and not a standalone CLI).
func isPortableWinBundle(exe, progDir string) bool {
	if progDir == "" || isInWinProgramDir(exe, progDir) {
		return false
	}
	if !strings.EqualFold(winBase(exe), "vpnlock.exe") {
		return false
	}
	return isWinBundleDir(filepath.Dir(exe))
}
