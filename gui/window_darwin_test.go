//go:build darwin

package main

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"

	"github.com/yourname/vpnlock/gui/internal/mocklicense"
	"github.com/yourname/vpnlock/gui/license"
)

var windowApp fyne.App

func TestMain(m *testing.M) {
	if os.Getenv("VPNLOCK_SCREENSHOTS") == "" && os.Getenv("VPNLOCK_DEV_FIXTURE_DIR") == "" {
		os.Exit(m.Run())
	}
	// GLFW needs the main thread. The test drives the window from a worker.
	windowApp = app.NewWithID("io.github.vpnlock.screenshots")
	exitCode := 1
	go func() {
		exitCode = m.Run()
		fyne.Do(windowApp.Quit)
	}()
	windowApp.Run()
	os.Exit(exitCode)
}

type fakeCore struct {
	path    string
	mu      sync.Mutex
	state   Status
	actions []string
}

func (c *fakeCore) read() Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.path != "" {
		return readStatusFile(c.path, 0)
	}
	return c.state
}

func (c *fakeCore) run(_ string, args ...string) (string, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.actions = append(c.actions, args[0])
	if len(args) > 2 && args[len(args)-2] == "--geo-file" {
		args = args[:len(args)-2]
	}
	switch args[0] {
	case "off":
		c.state.Active = false
		c.state.Enabled = false
		c.state.ActiveSince = 0
	case "on":
		c.state.Active = true
		c.state.Enabled = true
		c.state.ActiveSince = time.Now().Unix()
		fallthrough
	case "set":
		if len(args) == 3 && args[1] == "--server" {
			c.state.Servers = strings.Split(args[2], ",")
		} else {
			c.state.Direct = strings.Split(args[2], ",")
			c.state.Servers = strings.Split(args[4], ",")
			c.state.AllowLAN = args[5] == "--lan"
		}
	}
	c.state.Updated = "mock"
	if c.path != "" {
		b, err := json.Marshal(c.state)
		if err != nil {
			return "", err
		}
		return "", os.WriteFile(c.path, b, 0644)
	}
	return "", nil
}

func TestMacLicenseWindow(t *testing.T) {
	dir := os.Getenv("VPNLOCK_SCREENSHOTS")
	if dir == "" {
		t.Skip("set VPNLOCK_SCREENSHOTS to run a native window with a simulated core")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	m := mocklicense.New()
	t.Cleanup(m.Server.Close)
	d := license.Device{ID: "test-device", Name: "test-host", OS: "darwin", AppVersion: "test"}
	client := m.Client(d)
	store := license.NewStore(filepath.Join(t.TempDir(), "license.json"))
	core := &fakeCore{path: filepath.Join(t.TempDir(), "status.json")}
	var u *ui
	fyne.DoAndWait(func() {
		u = newUI(windowApp, client, store, core.read, core.run)
		u.setupTray()
		u.render()
		u.win.Show()
	})

	stop := make(chan struct{})
	defer close(stop)
	go u.runClock(stop)
	wait := func(description string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			var done bool
			fyne.DoAndWait(func() { done = ready() })
			if done {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", description)
	}
	capture := func(name string, window func() fyne.Window) {
		t.Helper()
		fyne.DoAndWait(func() { window().RequestFocus() })
		time.Sleep(650 * time.Millisecond)
		path := filepath.Join(dir, name+".png")
		helper := os.Getenv("VPNLOCK_NATIVE_CAPTURE")
		var err error
		var title string
		fyne.DoAndWait(func() {
			w := window()
			min, actual := w.Content().MinSize(), w.Canvas().Size()
			if actual.Height > min.Height+12 {
				t.Errorf("%s: window height %.0f exceeds content height %.0f", name, actual.Height, min.Height)
			}
			title = w.Title()
			if helper != "" {
				return
			}
			file, openErr := os.Create(path)
			if openErr != nil {
				err = openErr
				return
			}
			err = png.Encode(file, w.Canvas().Capture())
			if closeErr := file.Close(); err == nil {
				err = closeErr
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		if helper != "" {
			cmd := exec.Command(helper, strconv.Itoa(os.Getpid()), title, path)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("native capture: %v: %s", err, out)
			}
		}
	}

	mainWindow := func() fyne.Window { return u.win }
	capture("01-activation", mainWindow)
	fyne.DoAndWait(func() {
		u.key.SetText("NVL-9999-9999-9999-9999")
		u.activateKey()
	})
	wait("401 on activation", func() bool { return u.licenseError == license.ErrKeyNotFound.Error() })
	fyne.DoAndWait(func() { u.key.SetText("") })
	capture("02-key-error", mainWindow)

	fyne.DoAndWait(func() {
		u.key.SetText(mocklicense.Key)
		u.activateKey()
	})
	wait("clean activation without settings banner", func() bool {
		return u.licenseStatus() == license.Active && !u.requesting && !u.applySettings.Visible() && core.read().Updated == "" && !u.elapsed.Visible()
	})
	capture("03-protection-off", mainWindow)
	var offSize fyne.Size
	fyne.DoAndWait(func() {
		offSize = u.win.Canvas().Size()
		if u.closeHint.Visible() {
			t.Error("close hint must be hidden while protection is off")
		}
	})
	fyne.DoAndWait(u.onToggle)
	wait("protection on", func() bool {
		return !u.busy && u.st.Active && u.elapsed.Visible() && !u.applySettings.Visible() && u.title.Text == "Защита включена" && slices.Equal(u.st.Direct, []string{"ru"})
	})
	wait("elapsed seconds advance without a status rewrite", func() bool { return u.elapsed.Text != "" && u.elapsed.Text != "0:00:00" })
	capture("04-protection-on", mainWindow)
	fyne.DoAndWait(func() {
		if !u.check.Visible() || u.check.Text != "правила проверены ✓" ||
			strings.ReplaceAll(u.subtitle.Text, "\n", " ") != verifiedProtectionText([]string{"ru"}) {
			t.Error("missing subtitle or verification line")
		}
	})
	fyne.DoAndWait(func() {
		if !u.closeHint.Visible() || u.win.Canvas().Size().Height <= offSize.Height || u.win.Canvas().Size().Width != offSize.Width {
			t.Error("close hint must be visible and add height without changing width")
		}
	})
	fyne.DoAndWait(u.onToggle)
	wait("window shrinks when protection is switched off", func() bool {
		return !u.busy && !u.running() && !u.elapsed.Visible() && !u.closeHint.Visible() && u.win.Canvas().Size() == offSize
	})
	fyne.DoAndWait(u.onToggle)
	wait("protection on before editing settings", func() bool { return !u.busy && u.running() })

	fyne.DoAndWait(func() {
		u.openAdvanced()
		u.advanced.add.SetText("192.0.2.22")
		u.advanced.addEntries()
		u.advanced.lan.Tapped(&fyne.PointEvent{Position: fyne.NewPos(24, 22)})
		u.advanced.saveSettings()
	})
	wait("local addresses merged and LAN overridden", func() bool {
		st := core.read()
		return !u.busy && slices.Equal(st.Servers, []string{"192.0.2.10", "192.0.2.22"}) && !st.AllowLAN
	})
	// Let GLFW process the initial focus and cursor events before closing.
	time.Sleep(250 * time.Millisecond)
	fyne.DoAndWait(func() { u.advanced.win.Close() })
	wait("advanced window closed", func() bool { return u.advanced == nil })
	fyne.DoAndWait(u.openAdvanced)
	wait("reopened with local settings", func() bool {
		return u.advanced != nil && !u.advanced.lan.Checked && len(u.advanced.list.Objects) == 1
	})
	capture("06-advanced", func() fyne.Window { return u.advanced.win })
	fyne.DoAndWait(func() { u.advanced.win.Close() })

	m.SetAccount(license.Active, license.Settings{Direct: []string{"ru"}, Allow: []string{"192.0.2.11"}, AllowLAN: true})
	fyne.DoAndWait(u.checkLicense)
	wait("automatic address refresh preserves local settings", func() bool {
		st := core.read()
		return !u.requesting && !u.busy && !u.applySettings.Visible() && !st.AllowLAN &&
			slices.Equal(st.Servers, []string{"192.0.2.11", "192.0.2.22"})
	})
	fyne.DoAndWait(func() {
		u.coreError = "устаревшая ошибка"
		u.checkLicense()
	})
	wait("unchanged settings stay quiet and a successful refresh clears old errors", func() bool {
		return !u.requesting && !u.busy && !u.applySettings.Visible() && u.coreError == ""
	})

	m.SetAccount(license.Expired, license.Settings{Direct: []string{"by"}, Allow: []string{}, AllowLAN: true})
	fyne.DoAndWait(u.checkLicense)
	wait("subscription expired", func() bool { return u.licenseStatus() == license.Expired && !u.requesting })
	fyne.DoAndWait(func() {
		if !u.running() || u.toggle.Disabled() || !slices.Equal(core.read().Direct, []string{"ru"}) {
			t.Error("expiration must preserve protection and settings and allow switching off")
		}
	})
	fyne.DoAndWait(u.onToggle)
	wait("expired subscription can switch off only", func() bool { return !u.busy && !u.running() && u.toggle.Disabled() })
	capture("05-expired", mainWindow)

	m.SetAccount(license.Active, license.Settings{Direct: []string{"ru"}, Allow: []string{"192.0.2.11"}, AllowLAN: true})
	fyne.DoAndWait(u.checkLicense)
	wait("subscription active again", func() bool { return u.licenseStatus() == license.Active && !u.requesting && !u.busy })
	fyne.DoAndWait(u.onToggle)
	wait("protection on again", func() bool { return !u.busy && u.running() })

	m.SetCodes(0, 401, 0)
	fyne.DoAndWait(u.checkLicense)
	wait("401 revokes activation and preserves off button", func() bool {
		return u.licenseStatus() == "" && u.activation.Visible() && u.help.Visible() && u.running() && !u.toggle.Disabled()
	})
	fyne.DoAndWait(u.onToggle)
	wait("revoked activation can switch off", func() bool { return !u.busy && !u.running() })
	m.SetCodes(0, 0, 0)
	fyne.DoAndWait(func() {
		u.key.SetText(mocklicense.Key)
		u.activateKey()
	})
	wait("activated again", func() bool { return u.licenseStatus() == license.Active && !u.requesting && !u.busy })
	fyne.DoAndWait(u.onToggle)
	wait("enabled before unlink", func() bool { return !u.busy && u.running() })
	fyne.DoAndWait(func() {
		u.openAdvanced()
		u.core = func(string, ...string) (string, error) { return "", context.Canceled }
		u.advanced.unlinkConfirmed()
	})
	wait("refusing elevation preserves binding", func() bool {
		return !u.busy && !u.requesting && u.running() && u.licenseStatus() == license.Active && u.coreError != ""
	})
	fyne.DoAndWait(func() { u.core = core.run; u.advanced.unlinkConfirmed() })
	wait("off before unlink", func() bool { return !u.busy && !u.running() })
	wait("deactivation clears the license", func() bool { return u.licenseStatus() == "" && u.advanced == nil })
	state, err := store.Load()
	if err != nil || state.Response.Token != "" || state.Response.Account.ManageURL == "" {
		t.Fatalf("deactivation cache: %v", err)
	}
	_, err = u.session.Activate(context.Background(), mocklicense.Key)
	if err != nil {
		t.Fatal(err)
	}
	m.Server.Close()
	fyne.DoAndWait(u.checkLicense)
	wait("offline cache remains active", func() bool {
		return !u.requesting && u.licenseStatus() == license.Active && !u.toggle.Disabled()
	})
}

func TestDevLicenseWindow(t *testing.T) {
	fixture := os.Getenv("VPNLOCK_DEV_FIXTURE_DIR")
	if fixture == "" {
		t.Skip("set VPNLOCK_DEV_FIXTURE_DIR and build with the dev API base and public key")
	}
	pem, err := os.ReadFile(filepath.Join(fixture, "https.crt"))
	if err != nil {
		t.Fatal("dev TLS certificate unavailable")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(pem) {
		t.Fatal("invalid dev TLS certificate")
	}
	t.Setenv("GODEBUG", "x509usefallbackroots=1")
	x509.SetFallbackRoots(roots)
	activation, err := os.ReadFile(filepath.Join(fixture, "activation"))
	if err != nil {
		t.Fatal("dev activation fixture unavailable")
	}
	core := &fakeCore{path: filepath.Join(t.TempDir(), "status.json")}
	store := license.NewStore(filepath.Join(t.TempDir(), "license.json"))
	client := license.ConfiguredClient(license.Device{
		ID: strings.Repeat("a", 32), Name: "macOS integration test", OS: "darwin", AppVersion: "0.7.2",
	})
	var u *ui
	fyne.DoAndWait(func() {
		u = newUI(windowApp, client, store, core.read, core.run)
		u.win.Show()
		u.key.SetText(strings.TrimSpace(string(activation)))
		u.activateKey()
	})
	waitFor := func(label string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(10 * time.Second)
		for time.Now().Before(deadline) {
			var done bool
			fyne.DoAndWait(func() { done = ready() })
			if done {
				return
			}
			time.Sleep(25 * time.Millisecond)
		}
		var uiError string
		fyne.DoAndWait(func() { uiError = u.licenseError })
		t.Fatalf("%s timed out. Window error: %s", label, uiError)
	}
	waitFor("signed dev activation without settings banner", func() bool {
		return !u.requesting && !u.busy && u.licenseStatus() == license.Active && !u.applySettings.Visible() && core.read().Updated == ""
	})
	fyne.DoAndWait(u.onToggle)
	waitFor("simulated protection", func() bool {
		return !u.busy && u.st.Active && slices.Equal(core.read().Servers, []string{"192.0.2.10"})
	})
	fyne.DoAndWait(u.checkLicense)
	waitFor("signed dev status", func() bool { return u.licenseStatus() == license.Active && !u.requesting && !u.busy })
	fyne.DoAndWait(u.deactivate)
	waitFor("dev deactivate with protection retained", func() bool {
		return !u.requesting && u.licenseStatus() == "" && u.st.Active && !u.toggle.Disabled()
	})
}
