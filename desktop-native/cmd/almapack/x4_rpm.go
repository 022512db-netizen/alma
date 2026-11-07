package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"debug/elf"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path"
	"sort"
	"strings"
	"time"
)

// An rpm package, written in Go as rpmbuild lays it out (the rpm 4 format:
// lead, signature header, main header, gzip compressed cpio payload), so
// packaging needs no rpmbuild or fpm. The payload holds the same files as
// the Debian package; the package owns /opt/<name> and what it installs
// elsewhere, not the system directories around them.

// x4RPMInfo describes the package.
type x4RPMInfo struct {
	name, version, goarch string
	summary, description  string
	license, url, group   string
	requires              []string // sonames, as "libgtk-3.so.0()(64bit)"
	// z1_electron.go: %post and %postun ("": x4RPMScript).
	z1Post [2]string
	// z1_electron.go: %posttrans ("": none).
	z1PostTrans string
}

// rpm header tags and types.
const (
	x4RPMChar        = 1
	x4RPMInt16       = 3
	x4RPMInt32       = 4
	x4RPMString      = 6
	x4RPMBin         = 7
	x4RPMStringArray = 8
	x4RPMI18NString  = 9

	x4SenseLess   = 0x02
	x4SenseEqual  = 0x08
	x4SenseRPMLib = 1 << 24
)

// x4RPMTag is one tag of a header.
type x4RPMTag struct {
	tag, typ int32
	val      any // int32, []int32, []int16, string, []string, []byte
}

// x4RPMArch maps GOARCH to rpm's architectures and the lead's numbers.
var x4RPMArch = map[string]struct {
	arch string
	num  uint16
}{"amd64": {"x86_64", 1}, "arm64": {"aarch64", 19}}

// x4RPMVersion is v as an rpm version: no "-" (a pre-release sorts before
// its release with "~"), as debVersion makes the Debian one.
func x4RPMVersion(v string) string {
	v = strings.TrimPrefix(v, "v")
	if i := strings.IndexByte(v, '-'); i >= 0 {
		v = v[:i] + "~" + strings.ReplaceAll(v[i+1:], "-", ".")
	}
	return strings.ReplaceAll(v, "+", "~")
}

// x4RPMScript refreshes the desktop's caches after an install or removal,
// as electron-builder's after-install and after-remove scripts do.
const x4RPMScript = `if command -v update-mime-database >/dev/null 2>&1; then update-mime-database /usr/share/mime || true; fi
if command -v update-desktop-database >/dev/null 2>&1; then update-desktop-database /usr/share/applications || true; fi
if command -v gtk-update-icon-cache >/dev/null 2>&1; then gtk-update-icon-cache -q -t -f /usr/share/icons/hicolor || true; fi
`

// x4WriteRPM writes the rpm of entries (the Debian package's data).
func x4WriteRPM(out string, info x4RPMInfo, entries []x4Entry) error {
	arch, ok := x4RPMArch[info.goarch]
	if !ok {
		return fmt.Errorf("no rpm architecture for %s", info.goarch)
	}
	opt := "opt/" + info.name
	// The files rpm installs: /opt/<name> and below, and the files (not
	// the directories) elsewhere. rpm looks files up by path, so they
	// are sorted by it.
	var files []x4Entry
	for _, e := range entries {
		if e.typ == tar.TypeDir && e.name != opt && !strings.HasPrefix(e.name, opt+"/") && e.name != z1CompatDir {
			continue
		}
		files = append(files, e)
	}
	sort.Slice(files, func(i, j int) bool { return files[i].name < files[j].name })

	// Payload: cpio (newc) of "./<path>", gzip compressed.
	var payload bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&payload, gzip.BestCompression)
	// z1: rpm 6 (Fedora 44) refuses a package without a payload digest
	// ("does not verify: no digest"); the header carries both, as rpmbuild
	// 4.16+ writes them.
	rawSum := sha256.New()
	cpio := &x4Counter{w: io.MultiWriter(gz, rawSum)}
	var size int64
	for i, e := range files {
		mode, body := x4FileMode(e)
		x4Cpio(cpio, "./"+e.name, uint32(i+1), mode, uint32(e.mt), body)
		if e.typ != tar.TypeDir {
			size += int64(len(body))
		}
	}
	x4Cpio(cpio, "TRAILER!!!", 0, 0, 0, nil)
	if cpio.err != nil {
		return cpio.err
	}
	if err := gz.Close(); err != nil {
		return err
	}

	// File list.
	var (
		sizes, mtimes, flags, dirIndexes, devices, inodes, verify []int32
		modes, rdevs                                              []int16
		digests, links, users, groups, langs, baseNames, dirNames []string
	)
	dirIndex := map[string]int32{}
	for i, e := range files {
		mode, body := x4FileMode(e)
		fsize := int32(len(body))
		digest := ""
		switch e.typ {
		case tar.TypeDir:
			fsize = 4096
		case tar.TypeReg:
			digest = fmt.Sprintf("%x", sha256.Sum256(e.data))
		}
		sizes = append(sizes, fsize)
		modes = append(modes, int16(uint16(mode)))
		rdevs = append(rdevs, 0)
		mtimes = append(mtimes, int32(e.mt))
		digests = append(digests, digest)
		links = append(links, e.link)
		flags = append(flags, 0)
		users = append(users, "root")
		groups = append(groups, "root")
		devices = append(devices, 1)
		inodes = append(inodes, int32(i+1))
		langs = append(langs, "")
		verify = append(verify, -1)
		dir, base := path.Split("/" + e.name)
		idx, ok := dirIndex[dir]
		if !ok {
			idx = int32(len(dirNames))
			dirIndex[dir] = idx
			dirNames = append(dirNames, dir)
		}
		dirIndexes = append(dirIndexes, idx)
		baseNames = append(baseNames, base)
	}

	version := x4RPMVersion(info.version)
	const release = "1"
	reqNames := []string{"/bin/sh", "rpmlib(CompressedFileNames)", "rpmlib(FileDigests)", "rpmlib(PayloadFilesHavePrefix)"}
	reqFlags := []int32{0, x4SenseLess | x4SenseEqual | x4SenseRPMLib, x4SenseLess | x4SenseEqual | x4SenseRPMLib, x4SenseLess | x4SenseEqual | x4SenseRPMLib}
	reqVersions := []string{"", "3.0.4-1", "4.6.0-1", "4.0-1"}
	for _, r := range info.requires {
		reqNames = append(reqNames, r)
		reqFlags = append(reqFlags, 0)
		reqVersions = append(reqVersions, "")
	}
	evr := version + "-" + release
	provArch := map[string]string{"x86_64": "x86-64", "aarch64": "aarch-64"}[arch.arch]
	host, _ := os.Hostname()
	if host == "" {
		host = "localhost"
	}
	buildTime := int32(time.Now().Unix())
	if len(files) > 0 {
		buildTime = int32(files[0].mt)
	}
	tags := []x4RPMTag{
		{100, x4RPMStringArray, []string{"C"}}, // HEADERI18NTABLE
		{1000, x4RPMString, info.name},
		{1001, x4RPMString, version},
		{1002, x4RPMString, release},
		{1004, x4RPMI18NString, info.summary},
		{1005, x4RPMI18NString, info.description},
		{1006, x4RPMInt32, []int32{buildTime}},
		{1007, x4RPMString, host},
		{1009, x4RPMInt32, []int32{int32(size)}},
		{1014, x4RPMString, info.license},
		{1016, x4RPMI18NString, info.group},
		{1020, x4RPMString, info.url},
		{1021, x4RPMString, "linux"},
		{1022, x4RPMString, arch.arch},
		{1024, x4RPMString, z1Or(info.z1Post[0], x4RPMScript)}, // POSTIN
		{1026, x4RPMString, z1Or(info.z1Post[1], x4RPMScript)}, // POSTUN
		{1028, x4RPMInt32, sizes},
		{1030, x4RPMInt16, modes},
		{1033, x4RPMInt16, rdevs},
		{1034, x4RPMInt32, mtimes},
		{1035, x4RPMStringArray, digests},
		{1036, x4RPMStringArray, links},
		{1037, x4RPMInt32, flags},
		{1039, x4RPMStringArray, users},
		{1040, x4RPMStringArray, groups},
		{1044, x4RPMString, info.name + "-" + evr + ".src.rpm"}, // SOURCERPM: a binary package
		{1045, x4RPMInt32, verify},
		{1047, x4RPMStringArray, []string{info.name, info.name + "(" + provArch + ")"}},
		{1048, x4RPMInt32, reqFlags},
		{1049, x4RPMStringArray, reqNames},
		{1050, x4RPMStringArray, reqVersions},
		{1064, x4RPMString, "4.16.1"},  // RPMVERSION
		{1086, x4RPMString, "/bin/sh"}, // POSTINPROG
		{1088, x4RPMString, "/bin/sh"}, // POSTUNPROG
		{1095, x4RPMInt32, devices},
		{1096, x4RPMInt32, inodes},
		{1097, x4RPMStringArray, langs},
		{1112, x4RPMInt32, []int32{x4SenseEqual, x4SenseEqual}},
		{1113, x4RPMStringArray, []string{evr, evr}},
		{1116, x4RPMInt32, dirIndexes},
		{1117, x4RPMStringArray, baseNames},
		{1118, x4RPMStringArray, dirNames},
		{1124, x4RPMString, "cpio"},
		{1125, x4RPMString, "gzip"},
		{1126, x4RPMString, "9"},
		{5011, x4RPMInt32, []int32{8}}, // FILEDIGESTALGO: SHA-256
		{5092, x4RPMStringArray, []string{fmt.Sprintf("%x", sha256.Sum256(payload.Bytes()))}}, // PAYLOADDIGEST
		{5093, x4RPMInt32, []int32{8}},                                         // PAYLOADDIGESTALGO: SHA-256
		{5097, x4RPMStringArray, []string{fmt.Sprintf("%x", rawSum.Sum(nil))}}, // PAYLOADDIGESTALT
	}
	if info.z1PostTrans != "" {
		tags = append(tags,
			x4RPMTag{1152, x4RPMString, info.z1PostTrans}, // POSTTRANS
			x4RPMTag{1154, x4RPMString, "/bin/sh"})        // POSTTRANSPROG
	}
	header, err := x4RPMHeader(63, tags) // HEADERIMMUTABLE
	if err != nil {
		return err
	}

	md := md5.New()
	md.Write(header)
	md.Write(payload.Bytes())
	sigTags := []x4RPMTag{
		{269, x4RPMString, fmt.Sprintf("%x", sha1.Sum(header))},      // SHA1
		{273, x4RPMString, fmt.Sprintf("%x", sha256.Sum256(header))}, // SHA256
		{1000, x4RPMInt32, []int32{int32(len(header) + payload.Len())}},
		{1004, x4RPMBin, md.Sum(nil)},
		{1007, x4RPMInt32, []int32{int32(cpio.n)}},
	}
	sig, err := x4RPMHeader(62, sigTags) // HEADERSIGNATURES
	if err != nil {
		return err
	}
	if pad := len(sig) % 8; pad != 0 {
		sig = append(sig, make([]byte, 8-pad)...)
	}

	var lead [96]byte
	copy(lead[:], []byte{0xed, 0xab, 0xee, 0xdb, 3, 0})
	binary.BigEndian.PutUint16(lead[6:], 0) // binary
	binary.BigEndian.PutUint16(lead[8:], arch.num)
	copy(lead[10:76], info.name+"-"+evr)
	binary.BigEndian.PutUint16(lead[76:], 1) // linux
	binary.BigEndian.PutUint16(lead[78:], 5) // header-style signature

	f, err := os.Create(out)
	if err != nil {
		return err
	}
	for _, b := range [][]byte{lead[:], sig, header, payload.Bytes()} {
		if _, err := f.Write(b); err != nil {
			f.Close()
			return err
		}
	}
	return f.Close()
}

// x4FileMode is e's st_mode and its payload body (a symlink's is its
// target).
func x4FileMode(e x4Entry) (uint32, []byte) {
	switch e.typ {
	case tar.TypeDir:
		return 0o040000 | uint32(e.mode&0o7777), nil
	case tar.TypeSymlink:
		return 0o120000 | 0o777, []byte(e.link)
	}
	return 0o100000 | uint32(e.mode&0o7777), e.data
}

// x4Counter counts what goes through it and keeps the first error.
type x4Counter struct {
	w   io.Writer
	n   int64
	err error
}

func (c *x4Counter) Write(b []byte) (int, error) {
	if c.err != nil {
		return 0, c.err
	}
	n, err := c.w.Write(b)
	c.n += int64(n)
	c.err = err
	return n, err
}

func (c *x4Counter) pad() {
	if r := c.n % 4; r != 0 {
		c.Write(make([]byte, 4-r))
	}
}

// x4Cpio writes one newc entry.
func x4Cpio(w *x4Counter, name string, ino, mode, mtime uint32, body []byte) {
	nlink := uint32(1)
	if mode&0o170000 == 0o040000 {
		nlink = 2
	}
	fmt.Fprintf(w, "070701%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x%08x",
		ino, mode, 0, 0, nlink, mtime, len(body), 0, 0, 0, 0, len(name)+1, 0)
	w.Write(append([]byte(name), 0))
	w.pad()
	w.Write(body)
	w.pad()
}

// x4RPMHeader encodes a header: the region tag first, the others in tag
// order with their data in the same order, aligned by type, and the
// region's trailer last.
func x4RPMHeader(region int32, tags []x4RPMTag) ([]byte, error) {
	sort.Slice(tags, func(i, j int) bool { return tags[i].tag < tags[j].tag })
	var index, store bytes.Buffer
	entry := func(tag, typ, off, count int32) {
		binary.Write(&index, binary.BigEndian, []int32{tag, typ, off, count})
	}
	n := int32(len(tags) + 1)
	var entries bytes.Buffer
	for _, t := range tags {
		align := map[int32]int{x4RPMInt16: 2, x4RPMInt32: 4}[t.typ]
		for align > 0 && store.Len()%align != 0 {
			store.WriteByte(0)
		}
		off := int32(store.Len())
		var count int32
		switch v := t.val.(type) {
		case string:
			store.WriteString(v)
			store.WriteByte(0)
			count = 1
		case []string:
			for _, s := range v {
				store.WriteString(s)
				store.WriteByte(0)
			}
			count = int32(len(v))
		case []int32:
			binary.Write(&store, binary.BigEndian, v)
			count = int32(len(v))
		case []int16:
			binary.Write(&store, binary.BigEndian, v)
			count = int32(len(v))
		case []byte:
			store.Write(v)
			count = int32(len(v))
		default:
			return nil, fmt.Errorf("rpm tag %d: value %T", t.tag, t.val)
		}
		if count == 0 {
			return nil, fmt.Errorf("rpm tag %d is empty", t.tag)
		}
		binary.Write(&entries, binary.BigEndian, []int32{t.tag, t.typ, off, count})
	}
	// The region trailer: an entry saying the region covers all n entries.
	trailerOff := int32(store.Len())
	binary.Write(&store, binary.BigEndian, []int32{region, x4RPMBin, -16 * n, 16})
	entry(region, x4RPMBin, trailerOff, 16)
	index.Write(entries.Bytes())

	var h bytes.Buffer
	h.Write([]byte{0x8e, 0xad, 0xe8, 0x01, 0, 0, 0, 0})
	binary.Write(&h, binary.BigEndian, []int32{n, int32(store.Len())})
	h.Write(index.Bytes())
	h.Write(store.Bytes())
	return h.Bytes(), nil
}

// x4ELFNeeds is the sonames the executables need, as rpm's dependency
// generator writes them ("libgtk-3.so.0()(64bit)").
func x4ELFNeeds(exes ...string) []string {
	seen := map[string]bool{}
	var out []string
	for _, exe := range exes {
		f, err := elf.Open(exe)
		if err != nil {
			continue
		}
		libs, _ := f.ImportedLibraries()
		suffix := ""
		if f.Class == elf.ELFCLASS64 {
			suffix = "(64bit)"
		}
		f.Close()
		for _, lib := range libs {
			if strings.HasPrefix(lib, "ld-linux") {
				continue
			}
			r := lib + "()" + suffix
			if !seen[r] {
				seen[r] = true
				out = append(out, r)
			}
		}
	}
	sort.Strings(out)
	return out
}

func x4Time(unix int64) time.Time {
	if unix <= 0 {
		return time.Unix(0, 0)
	}
	return time.Unix(unix, 0)
}
