//go:build darwin

package main

import (
	"strings"
	"testing"
)

func TestLaunchdPlistEscapesPath(t *testing.T) {
	p := launchdPlist("com.vpnlock.refresh", "/Applications/a&b <c>.app/Contents/MacOS/vpnlock")
	want := "<string>/Applications/a&amp;b &lt;c&gt;.app/Contents/MacOS/vpnlock</string>"
	if !strings.Contains(p, want) {
		t.Fatalf("plist does not contain escaped path %q:\n%s", want, p)
	}
}

func TestCleanBundleSchedule(t *testing.T) {
	path := macApp + "/Contents/MacOS/vpnlock"
	target, err := daemonTarget(path, func() (string, error) { t.Fatal("unexpected CLI install"); return "", nil })
	if err != nil {
		t.Fatal(err)
	}
	p := launchdPlist(plistLabel, target)
	for _, expected := range []string{path + "</string><string>scheduled</string>", "<key>RunAtLoad</key><true/>", "<integer>60</integer>"} {
		if !strings.Contains(p, expected) {
			t.Fatal(expected)
		}
	}
}
