//go:build !linux

package main

// На macOS и Windows строка меню / трей есть всегда.
func trayAvailable() bool { return true }
