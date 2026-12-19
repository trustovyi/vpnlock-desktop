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
