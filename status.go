package main

import (
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"time"
)

// Status — то, что видит окно программы. Без секретов (токена подписки здесь нет),
// поэтому файл доступен на чтение всем, а config.json — только администратору.
type Status struct {
	GeoVersion string        `json:"geo_version,omitempty"`
	Version    string        `json:"version"`
	Enabled    bool          `json:"enabled"`
	Active     bool          `json:"active"`
	Servers    []string      `json:"servers"`
	SubHost    string        `json:"sub_host"`
	SubCount   int           `json:"sub_count"`
	SubUpdated string        `json:"sub_updated"`
	AllowLAN   bool          `json:"allow_lan"`
	LastError  string        `json:"last_error"`
	Checks     []Check       `json:"checks,omitempty"`
	Direct     []string      `json:"direct,omitempty"`
	SendHWID   bool          `json:"send_hwid,omitempty"`
	DirectNets int           `json:"direct_nets,omitempty"`
	Entries    []EntryStatus `json:"entries,omitempty"`
	Updated    string        `json:"updated"`
}

func statusPath() string { return filepath.Join(configDir(), "status.json") }

func writeStatus(errMsg string) {
	cfg := loadConfig()
	st := Status{
		Version:    version,
		Enabled:    cfg.Enabled,
		Active:     backendActive(),
		Servers:    cfg.Servers,
		SubCount:   len(cfg.SubServers),
		SubUpdated: cfg.SubUpdated,
		AllowLAN:   cfg.AllowLAN,
		LastError:  errMsg,
		Updated:    time.Now().Format("2006-01-02 15:04:05"),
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
	data, _ := json.MarshalIndent(st, "", "  ")
	_ = os.MkdirAll(configDir(), 0o755)
	tmp := statusPath() + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, statusPath())
	}
}
