package main

import (
	"archive/zip"
	"github.com/yourname/vpnlock/internal/update"
	"golang.org/x/sys/windows"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

func programDir() string {
	base, _ := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "vpnlock")
}
func installedBundle() bool {
	exe, _ := os.Executable()
	return programDir() != "" && strings.EqualFold(exe, filepath.Join(programDir(), "vpnlock.exe"))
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
func installPackage(file, v string, commit func() error) error {
	return replaceWindows(programDir(), file, v, commit)
}
func replaceWindows(dir, file, v string, commit func() error) error {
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
	archive, err := zip.OpenReader(file)
	if err != nil {
		return err
	}
	defer archive.Close()
	names := []string{"vpnlock.exe", "vpnlock-app.exe"}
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
	for _, name := range names {
		if !update.Exists(filepath.Join(stage, name)) {
			return update.Invalid
		}
	}
	if err = checkCore(filepath.Join(stage, names[0]), v); err != nil {
		return err
	}
	if err = commit(); err != nil {
		return err
	}
	// Windows permits renaming a running image. Never kill the service or GUI.
	var moved []string
	for _, name := range names {
		dst := filepath.Join(dir, name)
		err = os.Rename(dst, filepath.Join(stage, name+".old"))
		if err == nil {
			moved = append(moved, name)
			err = os.Rename(filepath.Join(stage, name), dst)
		}
		if err != nil {
			for i := len(moved) - 1; i >= 0; i-- {
				n := moved[i]
				// Move any replacement aside before restoring the running old image.
				if update.Exists(filepath.Join(dir, n)) {
					if os.Rename(filepath.Join(dir, n), filepath.Join(stage, n)) != nil {
						cleanup = false
						continue
					}
				}
				if os.Rename(filepath.Join(stage, n+".old"), filepath.Join(dir, n)) != nil {
					cleanup = false
				}
			}
			return err
		}
	}
	return nil
}
