package main

import (
	"errors"
	"testing"
)

func TestDaemonTarget(t *testing.T) {
	copied := func() (string, error) { return "/usr/local/bin/vpnlock", nil }
	cases := []struct {
		exe, want string
		err       error
	}{
		{"/Applications/vpnlock.app/Contents/MacOS/vpnlock", "/Applications/vpnlock.app/Contents/MacOS/vpnlock", nil},
		{"/Applications/vpn lock.app/Contents/MacOS/vpnlock", "/Applications/vpn lock.app/Contents/MacOS/vpnlock", nil},
		{"/Volumes/vpnlock/vpnlock.app/Contents/MacOS/vpnlock", "", errNotInApplications},
		{"/Users/a/Downloads/vpnlock.app/Contents/MacOS/vpnlock", "", errNotInApplications},
		{"/Users/a/Applications/vpnlock.app/Contents/MacOS/vpnlock", "", errNotInApplications},
		{"/Applications/Tools/vpnlock.app/Contents/MacOS/vpnlock", "", errNotInApplications},
		{"/private/var/folders/x/T/AppTranslocation/0A/d/vpnlock.app/Contents/MacOS/vpnlock", "", errNotInApplications},
		{"/Users/a/Downloads/vpnlock-darwin-arm64", "/usr/local/bin/vpnlock", nil},
		{"/Applications/vpnlock", "/usr/local/bin/vpnlock", nil},
	}
	for _, c := range cases {
		got, err := daemonTarget(c.exe, copied)
		if got != c.want || !errors.Is(err, c.err) {
			t.Errorf("daemonTarget(%q) = %q, %v; want %q, %v", c.exe, got, err, c.want, c.err)
		}
	}
}
