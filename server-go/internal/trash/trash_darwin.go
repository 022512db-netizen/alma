package trash

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func item(abs string) error {
	home, err := Home()
	if err != nil {
		return err
	}
	dir := filepath.Join(home, ".Trash")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	base := filepath.Base(abs)
	for n := 1; n < 10000; n++ {
		dst := filepath.Join(dir, candidate(base, n, st.IsDir()))
		if _, err := os.Lstat(dst); err == nil {
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return os.Rename(abs, dst)
	}
	return fmt.Errorf("trash: no free name for %s", base)
}
