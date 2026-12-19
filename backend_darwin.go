//go:build darwin

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
)

const pfctl = "/sbin/pfctl"

func tokenPath() string { return filepath.Join(configDir(), "pf.token") }

func pfRun(stdin string, args ...string) (string, error) {
	cmd := exec.Command(pfctl, args...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		return string(out), fmt.Errorf("pfctl %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out), nil
}

var tokenRe = regexp.MustCompile(`Token\s*:\s*(\d+)`)

func backendOn(p Plan) error {
	if len(p.Direct) > 0 {
		var b strings.Builder
		for _, d := range p.Direct {
			b.WriteString(fmtPrefix(d))
			b.WriteByte('\n')
		}
		_ = os.MkdirAll(filepath.Dir(p.DirectFile), 0o755)
		if err := os.WriteFile(p.DirectFile, []byte(b.String()), 0o644); err != nil {
			return err
		}
	}
	if _, err := pfRun(GenPf(p), "-a", pfAnchor, "-f", "-"); err != nil {
		return err
	}
	// включаем pf со своей «ссылкой», чтобы при выключении не сломать другие программы
	if _, err := os.Stat(tokenPath()); err != nil {
		out, err := pfRun("", "-E")
		if err != nil {
			return err
		}
		if m := tokenRe.FindStringSubmatch(out); m != nil {
			_ = os.MkdirAll(configDir(), 0o755)
			_ = os.WriteFile(tokenPath(), []byte(m[1]), 0o600)
		}
	}
	// сбросить уже установленные соединения, чтобы они не шли мимо VPN
	_, _ = pfRun("", "-F", "states")
	return nil
}

func backendOff() error {
	if _, err := pfRun("", "-a", pfAnchor, "-F", "all"); err != nil {
		return err
	}
	if tok, err := os.ReadFile(tokenPath()); err == nil {
		_, _ = pfRun("", "-X", strings.TrimSpace(string(tok)))
		_ = os.Remove(tokenPath())
	}
	return nil
}

func backendActive() bool {
	out, err := pfRun("", "-a", pfAnchor, "-sr")
	return err == nil && strings.Contains(out, "block")
}

func isAdmin() bool { return os.Geteuid() == 0 }

func elevate(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	fmt.Println("Нужны права администратора — введите пароль от Mac:")
	return syscall.Exec("/usr/bin/sudo", append([]string{"sudo", exe}, args...), os.Environ())
}

func pause() {}

func backendRules() (string, error) {
	return readPFRules(func(args ...string) (string, error) { return pfRun("", args...) }, time.Sleep)
}

type pfReader func(...string) (string, error)

func readPFRules(read pfReader, sleep func(time.Duration)) (string, error) {
	// A reload can replace optimizer-generated tables between -sr and -T show.
	// Start over with fresh rules; never combine members from different attempts.
	delays := [...]time.Duration{50, 150, 300, 500, 1000, 1000}
	for attempt := 0; ; attempt++ {
		stale := false
		rules, err := pfSnapshot(read, func(table string) (string, error) {
			members, err := read("-a", pfAnchor, "-t", table, "-T", "show")
			stale = err != nil && strings.HasPrefix(table, "__automatic_") && strings.Contains(members, "Table does not exist")
			return members, err
		})
		if !stale || attempt == len(delays) {
			return rules, err
		}
		sleep(delays[attempt] * time.Millisecond)
	}
}

func pfSnapshot(read pfReader, loadTable func(string) (string, error)) (string, error) {
	out, err := read("-a", pfAnchor, "-sr")
	if err != nil {
		return "", err
	}
	// pf должен быть включён, иначе правила лежат, но не работают
	info, _ := read("-s", "info")
	if !strings.Contains(info, "Status: Enabled") {
		return "", fmt.Errorf("фильтр pf выключен — правила не действуют")
	}
	if strings.Contains(out, pfDirectTable) {
		tbl, _ := read("-a", pfAnchor, "-t", pfDirectTable, "-T", "show")
		out += fmt.Sprintf("\n#direct_count %d\n", len(strings.Fields(tbl)))
	}
	allowed, err := pfAllowedPrefixes(out, loadTable)
	if err != nil {
		return "", err
	}
	for _, p := range allowed {
		out += "\n#vpnlock_allow " + fmtPrefix(p)
	}
	return out, nil
}
