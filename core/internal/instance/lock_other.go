//go:build !darwin && !linux && !windows

package instance

import (
	"errors"
	"os"
)

func Lock(dir, name string) (*os.File, error) {
	return nil, errors.New("unsupported platform for Tomo service locks")
}
