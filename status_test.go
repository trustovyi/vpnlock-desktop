package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/yourname/vpnlock/internal/boot"
)

func TestCleanStatusAndUpgrade(t *testing.T) {
	for _, legacy := range []bool{false, true} {
		dir := filepath.Join(t.TempDir(), "vpnlock")
		geo := filepath.Join(dir, "geo")
		if legacy {
			if err := os.MkdirAll(geo, 0700); err != nil {
				t.Fatal(err)
			}
		}
		if err := ensureStatusDir(dir); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(geo, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "status.json")
		for _, step := range []struct {
			active          bool
			now, boot, want int64
		}{
			{true, 100, 50, 100}, {true, 1900, 50, 100}, {true, 90000, 50, 100}, {true, 91000, 90500, 91000}, {false, 92000, 90500, 0}, {true, 93000, 90500, 93000},
		} {
			if err := publishStatus(dir, Status{Active: step.active, Updated: "test"}, step.now, step.boot); err != nil {
				t.Fatal(err)
			}
			var st Status
			data, err := os.ReadFile(path)
			if err != nil || json.Unmarshal(data, &st) != nil || st.ActiveSince != step.want {
				t.Fatalf("step %+v got %d: %v", step, st.ActiveSince, err)
			}
		}
		if runtime.GOOS != "windows" {
			for p, want := range map[string]os.FileMode{dir: 0711, geo: 0700, path: 0644} {
				info, err := os.Stat(p)
				if err != nil || info.Mode().Perm() != want {
					t.Fatalf("wrong permissions: %s %v %v", p, info, err)
				}
			}
		}
	}
}

func TestSystemStart(t *testing.T) {
	if v := boot.Start(); v <= 0 || v > time.Now().Unix() {
		t.Fatalf("bad boot time: %d", v)
	}
}

func TestApplicationTimePrecedesStatusWrite(t *testing.T) {
	dir := t.TempDir()
	if err := publishStatus(dir, Status{Active: true, ActiveSince: 100}, 110, 80); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "status.json"))
	var st Status
	if err != nil || json.Unmarshal(data, &st) != nil || st.ActiveSince != 100 {
		t.Fatal("lost application time")
	}
}
