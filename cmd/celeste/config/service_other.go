//go:build !linux

package config

func secretServiceAbsent() bool { return false }
