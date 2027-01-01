//go:build !darwin && !linux

package terminal

import "errors"

func startProcess(Options, string) (process, string, error) {
	return nil, "", errors.New("integrated terminals require macOS or Linux")
}
