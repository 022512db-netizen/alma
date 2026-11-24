package trash

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func item(abs string) error {
	root := os.Getenv("XDG_DATA_HOME")
	if root == "" || !filepath.IsAbs(root) {
		home, err := Home()
		if err != nil {
			return err
		}
		root = filepath.Join(home, ".local", "share")
	}
	files, info := filepath.Join(root, "Trash", "files"), filepath.Join(root, "Trash", "info")
	for _, d := range []string{files, info} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			return err
		}
	}
	st, err := os.Lstat(abs)
	if err != nil {
		return err
	}
	// The Path key: the absolute path, percent-encoded as a URL path.
	enc := (&url.URL{Path: abs}).EscapedPath()
	body := "[Trash Info]\nPath=" + enc + "\nDeletionDate=" + time.Now().Format("2006-01-02T15:04:05") + "\n"
	base := filepath.Base(abs)
	for n := 1; n < 10000; n++ {
		name := candidate(base, n, st.IsDir())
		ip := filepath.Join(info, name+".trashinfo")
		f, err := os.OpenFile(ip, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return err
		}
		_, werr := f.WriteString(body)
		if cerr := f.Close(); werr == nil {
			werr = cerr
		}
		dst := filepath.Join(files, name)
		if werr == nil {
			if _, err := os.Lstat(dst); err == nil {
				os.Remove(ip)
				continue
			}
			werr = os.Rename(abs, dst)
		}
		if werr != nil {
			os.Remove(ip)
			return werr
		}
		return nil
	}
	return fmt.Errorf("trash: no free name for %s", strings.TrimSpace(base))
}
