//go:build !windows

package main

func cmdStart(_ string) error  { return errPlatformUnsupported }
func cmdStop(_ string) error   { return errPlatformUnsupported }
func cmdStatus(_ string) error { return errPlatformUnsupported }
