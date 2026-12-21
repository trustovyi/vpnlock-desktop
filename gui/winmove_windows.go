//go:build windows

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/dialog"
	"golang.org/x/sys/windows"
)

func winProgramDir() string {
	base, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil || !filepath.IsAbs(base) {
		return ""
	}
	return filepath.Join(base, "vpnlock")
}

func currentGUIExe() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if s, err := filepath.EvalSymlinks(exe); err == nil && s != "" {
		return s
	}
	return exe
}

func protectedCleanupDirs() []string {
	ids := []*windows.KNOWNFOLDERID{
		windows.FOLDERID_Profile,
		windows.FOLDERID_Downloads,
		windows.FOLDERID_Desktop,
		windows.FOLDERID_Documents,
		windows.FOLDERID_ProgramFiles,
		windows.FOLDERID_ProgramFilesX86,
		windows.FOLDERID_ProgramData,
		windows.FOLDERID_Windows,
		windows.FOLDERID_RoamingAppData,
		windows.FOLDERID_LocalAppData,
	}
	var out []string
	for _, id := range ids {
		if p, err := windows.KnownFolderPath(id, 0); err == nil && p != "" {
			out = append(out, p)
		}
	}
	if tmp := os.TempDir(); tmp != "" {
		out = append(out, tmp)
	}
	return out
}

func waitForProcessExit(pid int, timeout time.Duration) {
	if pid <= 0 {
		return
	}
	h, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	ms := uint32(timeout.Milliseconds())
	if ms == 0 {
		ms = 5000
	}
	_, _ = windows.WaitForSingleObject(h, ms)
}

func readCoreVersion(path string) string {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, path, "--version")
	hideConsole(cmd)
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func (u *ui) relaunchMigratedWindows() bool {
	exe := currentGUIExe()
	prog := winProgramDir()
	if !isPortableWinApp(exe, prog) {
		return false
	}
	dstApp := filepath.Join(prog, "vpnlock-app.exe")
	dstCore := filepath.Join(prog, "vpnlock.exe")
	if !isRegularFile(dstApp) || !isRegularFile(dstCore) {
		return false
	}
	installedVer := readCoreVersion(dstCore)
	currentVer := u.session.Device().AppVersion
	if installedVer == "" || (currentVer != "" && installedVer != currentVer) {
		return false
	}
	oldDir := filepath.Dir(exe)
	cmd := exec.Command(dstApp, "--migrated-from", oldDir, "--wait-pid", strconv.Itoa(os.Getpid()))
	cmd.Dir = prog
	if err := cmd.Start(); err != nil {
		return false
	}
	os.Exit(0)
	return true
}

func (u *ui) startWindowsMigrationFlows() {
	exe := currentGUIExe()
	prog := winProgramDir()
	if prog == "" {
		return
	}
	if isWinAppInProgramDir(exe, prog) {
		fromDir, waitPID := parseMigrationArgs(os.Args[1:])
		if fromDir == "" {
			return
		}
		go func() {
			waitForProcessExit(waitPID, 5*time.Second)
			plan, ok := planOldDirCleanup(fromDir, prog, protectedCleanupDirs())
			if !ok {
				return
			}
			fyne.Do(func() {
				u.showOldDirCleanupDialog(plan)
			})
		}()
		return
	}
	if isPortableWinApp(exe, prog) && u.running() {
		go func() {
			time.Sleep(250 * time.Millisecond)
			fyne.Do(func() {
				if u.busy || !u.running() {
					return
				}
				d := dialog.NewConfirm(
					"Перенести System Kill Switch в Program Files?",
					"Автообновление работает из папки Program Files.\nПеренести System Kill Switch и добавить ярлык в «Пуск»?\nПравила брандмауэра не изменятся, защита не прервётся.",
					func(ok bool) {
						if ok {
							u.runCore("Переношу в Program Files…", "setup-updates")
						}
					},
					u.win,
				)
				d.SetConfirmText("Перенести")
				d.SetDismissText("Позже")
				d.Show()
			})
		}()
	}
}

func (u *ui) showOldDirCleanupDialog(plan cleanupPlan) {
	title := "Удалить старую папку?"
	body := "System Kill Switch перенесён в Program Files и добавлен в «Пуск».\nУдалить старую папку?\n\n" + plan.Dir
	if !plan.RemoveDir {
		title = "Удалить старые файлы?"
		body = "System Kill Switch перенесён в Program Files и добавлен в «Пуск».\nУдалить старые файлы из папки?\n\n" + plan.Dir
	}
	d := dialog.NewConfirm(title, body, func(ok bool) {
		if !ok {
			return
		}
		go func() {
			err := executeOldDirCleanup(plan, time.Sleep)
			if err != nil {
				fyne.Do(func() {
					dialog.ShowInformation("Удаление старой папки", "Не удалось удалить все файлы автоматически. Вы можете удалить их вручную:\n"+plan.Dir, u.win)
				})
			}
		}()
	}, u.win)
	d.SetConfirmText("Удалить")
	d.SetDismissText("Оставить")
	d.Show()
}
