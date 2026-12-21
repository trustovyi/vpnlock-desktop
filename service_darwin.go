package main

import (
	"github.com/yourname/vpnlock/internal/update"
	"golang.org/x/sys/unix"
	"os"
	"os/exec"
	"path/filepath"
)

const macApp = "/Applications/vpnlock.app"

func installedBundle() bool  { p, _ := os.Executable(); return p == macApp+"/Contents/MacOS/vpnlock" }
func canMigrateBundle() bool { return false }
func ensureBundleShortcut()  {}
func stagingRoot() string    { return "/Applications" }
func prepareControls(path string) error {
	err := os.Mkdir(path, 0700)
	if os.IsExist(err) {
		st, e := os.Lstat(path)
		if e != nil || !st.IsDir() {
			return update.Invalid
		}
	}
	if err != nil && !os.IsExist(err) {
		return err
	}
	return os.Chmod(path, os.ModeSticky|0777)
}
func installPackage(file, v string, commit func() error) error {
	return replaceApp(macApp, file, v, commit)
}
func replaceApp(target, file, v string, commit func() error) error {
	st, err := os.Lstat(target)
	if err != nil || !st.IsDir() {
		return update.Invalid
	}
	dir, err := os.MkdirTemp(filepath.Dir(target), ".vpnlock-stage-")
	if err != nil {
		return err
	}
	mount := filepath.Join(dir, "volume")
	attached := false
	defer func() {
		if attached && exec.Command("/usr/bin/hdiutil", "detach", "-force", mount).Run() != nil {
			return
		}
		_ = os.RemoveAll(dir)
	}()
	if err = os.Mkdir(mount, 0700); err != nil {
		return err
	}
	if err = exec.Command("/usr/bin/hdiutil", "attach", "-readonly", "-nobrowse", "-noautoopen", "-owners", "off", "-mountpoint", mount, file).Run(); err != nil {
		return err
	}
	attached = true
	stage := filepath.Join(dir, "vpnlock.app")
	if err = exec.Command("/usr/bin/ditto", "--noqtn", filepath.Join(mount, "vpnlock.app"), stage).Run(); err != nil {
		return err
	}
	if err = exec.Command("/usr/bin/hdiutil", "detach", mount).Run(); err != nil {
		return err
	}
	attached = false
	if err = filepath.Walk(stage, func(path string, info os.FileInfo, e error) error {
		if e != nil {
			return e
		}
		if !info.IsDir() && !info.Mode().IsRegular() {
			return update.Invalid
		}
		return os.Chmod(path, info.Mode().Perm()&0755)
	}); err != nil {
		return err
	}
	if err = exec.Command("/usr/bin/codesign", "--verify", "--deep", "--strict", stage).Run(); err != nil {
		return err
	}
	if err = checkCore(filepath.Join(stage, "Contents/MacOS/vpnlock"), v); err != nil {
		return err
	}
	if err = commit(); err != nil {
		return err
	}
	return unix.RenamexNp(stage, target, unix.RENAME_SWAP)
}
