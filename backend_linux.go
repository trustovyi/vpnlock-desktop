//go:build linux

package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"syscall"
)

func run(stdin, name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Stdin = strings.NewReader(stdin)
	out, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %v\n%s", name, err, out)
	}
	return nil
}

func nftBin() (string, error) {
	p, err := exec.LookPath("nft")
	if err != nil {
		return "", fmt.Errorf("не найден nft — установите пакет nftables (sudo apt install nftables)")
	}
	return p, nil
}

func backendOn(p Plan) error {
	nft, err := nftBin()
	if err != nil {
		return err
	}
	return run(GenNft(p), nft, "-f", "-")
}

func backendOff() error {
	nft, err := nftBin()
	if err != nil {
		return err
	}
	return run(GenNftOff(), nft, "-f", "-")
}

func backendActive() bool {
	nft, err := nftBin()
	if err != nil {
		return false
	}
	return exec.Command(nft, "list", "table", "inet", nftTable).Run() == nil
}

func isAdmin() bool { return os.Geteuid() == 0 }

func elevate(args []string) error { return sudoExec(args) }

func sudoExec(args []string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	sudo, err := exec.LookPath("sudo")
	if err != nil {
		return fmt.Errorf("нужны права root: запустите через sudo")
	}
	fmt.Println("Нужны права администратора — введите пароль:")
	return syscall.Exec(sudo, append([]string{"sudo", exe}, args...), os.Environ())
}

func pause() {}

func backendRules() (string, error) {
	nft, err := nftBin()
	if err != nil {
		return "", err
	}
	out, err := exec.Command(nft, "list", "table", "inet", nftTable).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("правил vpnlock в nftables нет")
	}
	return string(out), nil
}
