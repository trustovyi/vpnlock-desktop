//go:build !windows

package main

func (u *ui) relaunchMigratedWindows() bool { return false }
func (u *ui) startWindowsMigrationFlows()   {}
