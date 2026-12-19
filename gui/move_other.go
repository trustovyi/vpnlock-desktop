//go:build !darwin

package main

// Перенос в «Программы» нужен только на macOS.
func mustMove() bool                                  { return false }
func moveTarget() string                              { return "" }
func moveAndRelaunch() error                          { return nil }
func nativeAlert(title, info, ok, cancel string) bool { return false }
