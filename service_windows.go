package main

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/yourname/vpnlock/internal/update"
	"golang.org/x/sys/windows"
)

var windowsBundleNames = []string{"vpnlock.exe", "vpnlock-app.exe"}

func programDir() string {
	base, _ := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "vpnlock")
}

func startMenuShortcutPath() string {
	base, err := windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, 0)
	if err != nil || !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "System Kill Switch.lnk")
}

var currentExePath = func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if s, err := filepath.EvalSymlinks(exe); err == nil && s != "" {
		return s
	}
	return exe
}

func installedBundle() bool {
	return isInWinProgramDir(currentExePath(), programDir())
}

func canMigrateBundle() bool {
	return isPortableWinBundle(currentExePath(), programDir())
}

func stagingRoot() string { return programDir() }

func prepareControls(path string) error {
	if err := os.Mkdir(path, 0700); err != nil {
		if !os.IsExist(err) {
			return err
		}
		st, e := os.Lstat(path)
		if e != nil || !st.IsDir() {
			return update.Invalid
		}
		return nil
	}
	return exec.Command("icacls.exe", path, "/grant", "*S-1-5-32-545:(OI)(CI)M").Run()
}

func ensureBundleShortcut() {
	prog := programDir()
	lnk := startMenuShortcutPath()
	if prog == "" || lnk == "" || update.Exists(lnk) {
		return
	}
	_ = createStartMenuShortcut(lnk, filepath.Join(prog, "vpnlock-app.exe"))
}

func createStartMenuShortcut(lnkPath, targetExe string) error {
	if lnkPath == "" || targetExe == "" {
		return fmt.Errorf("shortcut path empty")
	}
	if err := os.MkdirAll(filepath.Dir(lnkPath), 0755); err != nil {
		return err
	}
	q := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }
	script := fmt.Sprintf(`$ErrorActionPreference = 'Stop'
$ws = New-Object -ComObject WScript.Shell
$s = $ws.CreateShortcut(%s)
$s.TargetPath = %s
$s.WorkingDirectory = %s
$s.IconLocation = %s
$s.Description = 'System Kill Switch'
$s.Save()
`, q(lnkPath), q(targetExe), q(filepath.Dir(targetExe)), q(targetExe+",0"))
	if err := ps(script); err != nil {
		return err
	}
	// Clean up legacy shortcut name if migrating from an older build.
	legacy := filepath.Join(filepath.Dir(lnkPath), "vpnlock.lnk")
	if !sameWinPath(legacy, lnkPath) {
		_ = os.Remove(legacy)
	}
	return nil
}

func installPackage(file, v string, commit func() error) error {
	prog := programDir()
	if err := replaceWindows(prog, file, v, commit); err != nil {
		return err
	}
	ensureBundleShortcut()
	return nil
}

// migrateWindowsBundle copies vpnlock.exe and vpnlock-app.exe from srcDir into
// dstDir, verifies the copied core version, and creates the Start Menu shortcut.
// It never touches Windows Firewall rules.
func migrateWindowsBundle(srcDir, dstDir, v, shortcutPath string) error {
	if err := installWindowsFromDir(srcDir, dstDir, v); err != nil {
		return err
	}
	if shortcutPath != "" {
		if err := createStartMenuShortcut(shortcutPath, filepath.Join(dstDir, "vpnlock-app.exe")); err != nil {
			return err
		}
	}
	return nil
}

func installWindowsFromDir(srcDir, dstDir, v string) error {
	return installWindowsFiles(dstDir, func(stage string) error {
		for _, name := range windowsBundleNames {
			srcPath := filepath.Join(srcDir, name)
			st, err := os.Lstat(srcPath)
			if err != nil || !st.Mode().IsRegular() || st.Size() > 256<<20 {
				return update.Invalid
			}
			src, err := os.Open(srcPath)
			if err != nil {
				return err
			}
			dst, err := os.OpenFile(filepath.Join(stage, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0755)
			if err != nil {
				src.Close()
				return err
			}
			_, copyErr := io.Copy(dst, io.LimitReader(src, (256<<20)+1))
			src.Close()
			closeErr := dst.Close()
			if copyErr != nil {
				return copyErr
			}
			if closeErr != nil {
				return closeErr
			}
		}
		return nil
	}, v, nil)
}

func replaceWindows(dir, file, v string, commit func() error) error {
	return installWindowsFiles(dir, func(stage string) error {
		archive, err := zip.OpenReader(file)
		if err != nil {
			return err
		}
		defer archive.Close()
		for _, entry := range archive.File {
			if entry.Name == "vpnlock/" && entry.FileInfo().IsDir() {
				continue
			}
			if (entry.Name != "vpnlock/vpnlock.exe" && entry.Name != "vpnlock/vpnlock-app.exe") || !entry.Mode().IsRegular() || entry.UncompressedSize64 > 256<<20 {
				return update.Invalid
			}
			src, e := entry.Open()
			if e != nil {
				return e
			}
			dst, e := os.OpenFile(filepath.Join(stage, filepath.Base(entry.Name)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0700)
			if e != nil {
				src.Close()
				return e
			}
			_, e = io.Copy(dst, src)
			src.Close()
			closed := dst.Close()
			if e != nil {
				return e
			}
			if closed != nil {
				return closed
			}
		}
		return nil
	}, v, commit)
}

func installWindowsFiles(dir string, populate func(stage string) error, v string, commit func() error) error {
	if dir == "" || !filepath.IsAbs(dir) {
		return update.Invalid
	}
	if st, err := os.Lstat(dir); err != nil {
		if !os.IsNotExist(err) {
			return err
		}
		if err := os.MkdirAll(dir, 0755); err != nil {
			return err
		}
	} else if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
		return update.Invalid
	}
	stage, err := os.MkdirTemp(dir, ".stage-")
	if err != nil {
		return err
	}
	cleanup := true
	defer func() {
		if cleanup {
			// Running executables can still hold their old images until exit.
			if os.RemoveAll(stage) != nil {
				for _, name := range []string{"vpnlock.exe.old", "vpnlock-app.exe.old", ""} {
					path := filepath.Join(stage, name)
					if ptr, e := windows.UTF16PtrFromString(path); e == nil && update.Exists(path) {
						_ = windows.MoveFileEx(ptr, nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
					}
				}
			}
		}
	}()
	if err = populate(stage); err != nil {
		return err
	}
	for _, name := range windowsBundleNames {
		if !update.Exists(filepath.Join(stage, name)) {
			return update.Invalid
		}
	}
	if err = checkCore(filepath.Join(stage, windowsBundleNames[0]), v); err != nil {
		return err
	}
	if commit != nil {
		if err = commit(); err != nil {
			return err
		}
	}
	// Windows permits renaming a running image. Never kill the service or GUI.
	type swapped struct {
		name    string
		existed bool
	}
	var moved []swapped
	for _, name := range windowsBundleNames {
		dst := filepath.Join(dir, name)
		existed := update.Exists(dst)
		if existed {
			err = os.Rename(dst, filepath.Join(stage, name+".old"))
		} else {
			err = nil
		}
		if err == nil {
			moved = append(moved, swapped{name: name, existed: existed})
			err = os.Rename(filepath.Join(stage, name), dst)
		}
		if err != nil {
			for i := len(moved) - 1; i >= 0; i-- {
				m := moved[i]
				dstPath := filepath.Join(dir, m.name)
				// Move any replacement aside before restoring the running old image.
				if update.Exists(dstPath) {
					if os.Rename(dstPath, filepath.Join(stage, m.name)) != nil {
						cleanup = false
						continue
					}
				}
				if m.existed {
					if os.Rename(filepath.Join(stage, m.name+".old"), dstPath) != nil {
						cleanup = false
					}
				}
			}
			return err
		}
	}
	return nil
}
