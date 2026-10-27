//go:build !windows

package main

const autostartTaskName = "CCProxy"

func autostartInstalled() bool { return false }

func cmdInstall(_ string) error   { return errPlatformUnsupported }
func cmdUninstall(_ string) error { return errPlatformUnsupported }
