package main

import (
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/yourname/vpnlock/internal/boot"
)

// Status — то, что видит окно программы. Без секретов (токена подписки здесь нет),
// поэтому файл доступен на чтение всем, а config.json — только администратору.
type Status struct {
	ActiveSince int64         `json:"active_since,omitempty"`
	GeoVersion  string        `json:"geo_version,omitempty"`
	Version     string        `json:"version"`
	Enabled     bool          `json:"enabled"`
	Active      bool          `json:"active"`
	Servers     []string      `json:"servers"`
	SubHost     string        `json:"sub_host"`
	SubCount    int           `json:"sub_count"`
	SubUpdated  string        `json:"sub_updated"`
	AllowLAN    bool          `json:"allow_lan"`
	LastError   string        `json:"last_error"`
	Checks      []Check       `json:"checks,omitempty"`
	Direct      []string      `json:"direct,omitempty"`
	SendHWID    bool          `json:"send_hwid,omitempty"`
	DirectNets  int           `json:"direct_nets,omitempty"`
	Entries     []EntryStatus `json:"entries,omitempty"`
	Updated     string        `json:"updated"`
}

func writeStatus(errMsg string) {
	cfg := loadConfig()
	st := Status{
		Version:     version,
		ActiveSince: appliedAt,
		Enabled:     cfg.Enabled,
		Active:      backendActive(),
		Servers:     cfg.Servers,
		SubCount:    len(cfg.SubServers),
		SubUpdated:  cfg.SubUpdated,
		AllowLAN:    cfg.AllowLAN,
		LastError:   errMsg,
		Updated:     time.Now().Format("2006-01-02 15:04:05"),
	}
	st.Entries = cfg.Entries
	st.Direct = cfg.Direct
	st.GeoVersion = cfg.GeoVersion
	st.SendHWID = cfg.SendHWID
	direct := mustDirect(cfg.Direct)
	st.DirectNets = len(direct)
	if st.Active {
		st.Checks = verifyRules(parsePrefixes(cfg.Applied), direct)
	}
	if u, err := url.Parse(cfg.Subscription); err == nil && cfg.Subscription != "" {
		st.SubHost = u.Host
	}
	if err := publishStatus(configDir(), st, time.Now().Unix(), boot.Start()); err != nil {
		fmt.Fprintln(os.Stderr, "Не удалось записать состояние защиты:", err)
	}
}

// The first geo import may already have created the parent with mode 0700.
// Allow traversal to the public status file only. Never chmod private children.
func ensureStatusDir(dir string) error {
	if err := os.MkdirAll(dir, 0711); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("invalid status directory")
	}
	if info.Mode().Perm() == 0700 {
		return os.Chmod(dir, 0711)
	}
	return nil
}

func publishStatus(dir string, st Status, now, bootTime int64) error {
	if err := ensureStatusDir(dir); err != nil {
		return err
	}
	path := filepath.Join(dir, "status.json")
	if !st.Active {
		st.ActiveSince = 0
	} else if st.ActiveSince <= 0 {
		st.ActiveSince = now
		var old Status
		if b, err := os.ReadFile(path); err == nil && json.Unmarshal(b, &old) == nil && old.Active &&
			old.ActiveSince > 0 && old.ActiveSince >= bootTime && old.ActiveSince <= now {
			st.ActiveSince = old.ActiveSince
		}
	}
	// refresh and the GUI command can finish concurrently.
	f, err := os.CreateTemp(dir, ".status-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	err = json.NewEncoder(f).Encode(st)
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
	return os.Rename(f.Name(), path)
}
