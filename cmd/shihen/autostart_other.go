//go:build !darwin || ios

package main

func migrateLoginItem() error { return nil }

func lockedAtLaunch() bool { return false }
