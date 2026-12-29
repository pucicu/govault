//go:build !darwin

package main

// authenticate has no Touch ID to ask outside macOS; Windows Hello and
// Linux follow later (roadmap 5.1).
func authenticate(string) error { return errTouchIDUnavailable }
