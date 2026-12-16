//go:build windows

package main

import "errors"

// freeBytes is not implemented on Windows, so usb mode is unavailable there.
func freeBytes(path string) (uint64, error) {
	return 0, errors.New("usb mode is not supported on Windows")
}
