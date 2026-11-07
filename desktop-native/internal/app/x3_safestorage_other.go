//go:build !darwin && !linux && !windows

package app

import "errors"

func x3SafeStorageUnsealer(string) (func(string) (string, error), error) {
	return nil, errors.ErrUnsupported
}
