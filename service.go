//go:build windows || darwin

package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/yourname/vpnlock/geoip"
	"github.com/yourname/vpnlock/internal/boot"
	"github.com/yourname/vpnlock/internal/update"
)

func checkCore(path, v string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, path, "--version").Output()
	if err != nil || strings.TrimSpace(string(out)) != v {
		return update.Invalid
	}
	return nil
}

func writePublic(dir, name string, data []byte) error {
	f, err := os.CreateTemp(dir, ".state-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	if err == nil {
		err = f.Chmod(0644)
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}

func refreshDue(dir string, now time.Time, bootTime int64) bool {
	if tryStamp, err := os.Stat(filepath.Join(dir, "refresh.try")); err == nil {
		if age := now.Sub(tryStamp.ModTime()); age >= 0 && age < 5*time.Minute && tryStamp.ModTime().Unix() >= bootTime {
			return false
		}
	}
	stamp, err := os.Stat(filepath.Join(dir, "refresh.time"))
	return err != nil || now.Sub(stamp.ModTime()) >= 30*time.Minute || now.Sub(stamp.ModTime()) < 0 || stamp.ModTime().Unix() < bootTime
}

// Only the system scheduler invokes this entry point. A manual update must
// never trigger firewall changes. Firewall refresh has its own 30-minute clock
// (with a 5-minute backoff on errors so retries never fire every minute).
func scheduled() error {
	dir := configDir()
	if err := ensureStatusDir(dir); err != nil {
		return err
	}
	var refreshErr error
	if refreshDue(dir, time.Now(), boot.Start()) {
		_ = writePublic(dir, "refresh.try", nil)
		refreshErr = refresh()
		if refreshErr != nil {
			writeStatus(refreshErr.Error())
		} else {
			writeStatus("")
		}
		if refreshErr == nil {
			_ = writePublic(dir, "refresh.time", nil)
		}
	}
	if !installedBundle() {
		return refreshErr
	}
	ensureBundleShortcut()
	controls := filepath.Join(dir, "update-controls")
	if err := prepareControls(controls); err != nil {
		return err
	}
	state := update.Read(dir)
	manual := os.Remove(update.Flag(dir, "request")) == nil
	age := time.Since(time.Unix(state.Checked, 0))
	if !manual && age >= 0 && age < 30*time.Minute {
		return refreshErr
	}
	job := update.Job{Base: update.Base, Current: version, Key: geoip.ReleaseKey(), Name: update.PackageName(runtime.GOOS, runtime.GOARCH),
		Temp: stagingRoot(), Install: installPackage, Authorize: func(v, h string) error { return update.Confirm(geoBase, geoip.Key(), v, h) }}
	next := job.Run(func() bool { return !update.Exists(update.Flag(dir, "disabled")) }, manual)
	if next.Installed == "" && state.Installed == version {
		next.Installed = state.Installed
	}
	data, _ := json.Marshal(next)
	if err := writePublic(dir, "update.json", data); err != nil {
		return err
	}
	return refreshErr
}
