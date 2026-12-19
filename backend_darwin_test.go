package main

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestPFReloadReplacesAutomaticTable(t *testing.T) {
	reads, waits := 0, 0
	read := func(args ...string) (string, error) {
		switch args[len(args)-1] {
		case "-sr":
			reads++
			if reads == 1 {
				return "pass out quick inet to <__automatic_old> no state\n", nil
			}
			return "pass out quick inet to <__automatic_new> no state\n", nil
		case "info":
			return "Status: Enabled", nil
		case "show":
			switch args[3] {
			case "__automatic_old":
				return "pfctl: Table does not exist", errors.New("exit status 255")
			case "__automatic_new":
				return "192.0.2.10", nil
			}
		}
		t.Fatal("unexpected PF command")
		return "", nil
	}
	out, err := readPFRules(read, func(time.Duration) { waits++ })
	if err != nil || reads != 2 || waits != 1 || strings.Contains(out, "__automatic_old") || !strings.Contains(out, "#vpnlock_allow 192.0.2.10") {
		t.Fatal("expected only the refreshed snapshot")
	}
}

func TestPFSnapshotFailures(t *testing.T) {
	for _, tc := range []struct {
		name, table, message string
		attempts             int
	}{
		{"persistent", "__automatic_test", "Table does not exist", 7},
		{"named", "vpnlock_named", "Table does not exist", 1},
		{"permission", "__automatic_test", "Permission denied", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			var elapsed time.Duration
			failure := errors.New("read failed")
			out, err := readPFRules(func(args ...string) (string, error) {
				switch args[len(args)-1] {
				case "-sr":
					calls++
					return "pass out quick inet to <" + tc.table + "> no state", nil
				case "info":
					return "Status: Enabled", nil
				case "show":
					return tc.message, failure
				}
				t.Fatal("unexpected PF command")
				return "", nil
			}, func(d time.Duration) { elapsed += d })
			if out != "" || !errors.Is(err, failure) || calls != tc.attempts || elapsed > 3*time.Second || (calls == 1 && elapsed != 0) {
				t.Fatal("incorrect retry or swallowed PF error")
			}
		})
	}
}
