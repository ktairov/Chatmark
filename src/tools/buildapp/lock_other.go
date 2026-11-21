//go:build !darwin

package main

import (
	"errors"
	"os"
)

func buildLock() (*os.File, error) { return nil, errors.New("Native packaging requires macOS") }
