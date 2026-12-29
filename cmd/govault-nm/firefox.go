package main

import (
	"fmt"
	"os"

	"github.com/txchen/govault/internal/nativemsg"
)

// manageFirefox writes or removes this executable's Firefox registration.
func manageFirefox(install bool) error {
	if !install {
		path, err := nativemsg.UnregisterFirefox()
		if err == nil {
			fmt.Println("removed", path)
		}
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := nativemsg.RegisterFirefox(exe)
	if err == nil {
		fmt.Println("registered", exe, "in", path)
	}
	return err
}
