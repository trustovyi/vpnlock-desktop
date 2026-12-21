package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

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

func isWinPathOrSubpath(path, parent string) bool {
	cp, cpar := cleanWinPath(path), cleanWinPath(parent)
	if cp == "" || cpar == "" {
		return false
	}
	if strings.EqualFold(cp, cpar) {
		return true
	}
	prefix := cpar
	if !strings.HasSuffix(prefix, `\`) {
		prefix += `\`
	}
	return len(cp) > len(prefix) && strings.EqualFold(cp[:len(prefix)], prefix)
}

func isWinAppInProgramDir(exe, progDir string) bool {
	if progDir == "" {
		return false
	}
	return sameWinPath(exe, winJoin(progDir, "vpnlock-app.exe"))
}

func isRegularFile(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && st.Mode().IsRegular()
}

func isPortableWinApp(exe, progDir string) bool {
	if progDir == "" || isWinAppInProgramDir(exe, progDir) {
		return false
	}
	if !strings.EqualFold(winBase(exe), "vpnlock-app.exe") {
		return false
	}
	return isRegularFile(filepath.Join(filepath.Dir(exe), "vpnlock.exe"))
}

func parseMigrationArgs(args []string) (fromDir string, waitPID int) {
	for i := 0; i < len(args); i++ {
		switch args[i] {
		case "--migrated-from":
			if i+1 < len(args) {
				i++
				fromDir = strings.TrimSpace(args[i])
			}
		case "--wait-pid":
			if i+1 < len(args) {
				i++
				if pid, err := strconv.Atoi(strings.TrimSpace(args[i])); err == nil && pid > 0 {
					waitPID = pid
				}
			}
		}
	}
	return fromDir, waitPID
}

type cleanupPlan struct {
	Dir       string
	Files     []string
	RemoveDir bool
}

func isProtectedCleanupDir(dir string, protected []string) bool {
	c := cleanWinPath(dir)
	if c == "" || c == `\` || (len(c) == 3 && c[1] == ':' && c[2] == '\\') || (len(c) == 2 && c[1] == ':') {
		return true
	}
	if strings.HasPrefix(c, `\\`) {
		return true
	}
	for _, p := range protected {
		if sameWinPath(c, p) {
			return true
		}
	}
	return false
}

// planOldDirCleanup validates oldDir and builds a safe deletion plan:
// only known vpnlock executables are removed, and oldDir itself is marked for
// empty-directory removal only if no other entries exist and it is not protected.
func planOldDirCleanup(oldDir, progDir string, protected []string) (cleanupPlan, bool) {
	if oldDir == "" || progDir == "" {
		return cleanupPlan{}, false
	}
	if isWinPathOrSubpath(oldDir, progDir) || isWinPathOrSubpath(progDir, oldDir) {
		return cleanupPlan{}, false
	}
	st, err := os.Lstat(oldDir)
	if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return cleanupPlan{}, false
	}
	entries, err := os.ReadDir(oldDir)
	if err != nil {
		return cleanupPlan{}, false
	}
	var files []string
	hasOther := false
	for _, entry := range entries {
		name := entry.Name()
		if strings.EqualFold(name, "vpnlock.exe") || strings.EqualFold(name, "vpnlock-app.exe") {
			if isRegularFile(filepath.Join(oldDir, name)) {
				files = append(files, name)
				continue
			}
		}
		hasOther = true
	}
	if len(files) == 0 {
		return cleanupPlan{}, false
	}
	removeDir := !hasOther && !isProtectedCleanupDir(oldDir, protected)
	return cleanupPlan{Dir: oldDir, Files: files, RemoveDir: removeDir}, true
}

func removeWithRetry(path string, wait func(time.Duration)) error {
	var err error
	for attempt := 0; attempt < 6; attempt++ {
		err = os.Remove(path)
		if err == nil || os.IsNotExist(err) {
			return nil
		}
		if wait != nil {
			wait(250 * time.Millisecond)
		}
	}
	return err
}

func executeOldDirCleanup(plan cleanupPlan, wait func(time.Duration)) error {
	for _, name := range plan.Files {
		if err := removeWithRetry(filepath.Join(plan.Dir, name), wait); err != nil {
			return err
		}
	}
	if plan.RemoveDir {
		// os.Remove only removes an empty directory, never recursing into user data.
		if err := removeWithRetry(plan.Dir, wait); err != nil {
			return err
		}
	}
	return nil
}
