//go:build !darwin && !linux

package embedrun

import "errors"

// mapFile is not used here: loadNet reads the file into memory.
func mapFile(string) ([]byte, func(), error) {
	return nil, nil, errors.New("embedrun: no file mapping")
}
