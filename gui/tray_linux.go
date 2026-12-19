//go:build linux

package main

import "github.com/godbus/dbus/v5"

// trayAvailable — есть ли на рабочем столе трей (StatusNotifier). В GNOME без расширения
// AppIndicator его нет: тогда окно не прячем при закрытии, иначе его не вернуть.
func trayAvailable() bool {
	conn, err := dbus.SessionBus()
	if err != nil {
		return false
	}
	var has bool
	err = conn.BusObject().Call("org.freedesktop.DBus.NameHasOwner", 0, "org.kde.StatusNotifierWatcher").Store(&has)
	return err == nil && has
}
