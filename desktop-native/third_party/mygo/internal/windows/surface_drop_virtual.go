//go:build windows && (amd64 || arm64)

package windows

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"
)

// Files dragged out of an archive window (WinRAR, 7-Zip, a zip folder) or a
// mail attachment are virtual: the data object's CF_HDROP, when it has
// one, names them by a bare relative name that points nowhere, and their
// bytes come as FileGroupDescriptorW and FileContents, as Chromium reads
// them into the File of a drop. droppedPaths writes those bytes to a
// temporary folder and gives their paths instead.

const (
	fileDescriptorSize = 592 // FILEDESCRIPTORW
	fileDescriptorName = 72  // its cFileName
	fileDescriptorAttr = 36  // its dwFileAttributes
	fileAttrDirectory  = 0x10
)

// dropAbsolute is localFilePath.ts isAbsolutePath: POSIX /x, C:\x or C:/x,
// and UNC \\server\share.
func dropAbsolute(p string) bool {
	return strings.HasPrefix(p, "/") || strings.HasPrefix(p, `\\`) ||
		len(p) > 2 && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// withVirtualFiles replaces the relative paths of a drop (and fills in a
// drop with none) with the virtual files of data, written to disk.
func withVirtualFiles(data uintptr, paths []string) []string {
	relative := len(paths) == 0
	for _, p := range paths {
		if !dropAbsolute(p) {
			relative = true
		}
	}
	if !relative {
		return paths
	}
	virtual := droppedVirtualFiles(data)
	if len(virtual) == 0 {
		return paths
	}
	if len(paths) == 0 {
		return virtual
	}
	byName := map[string]string{}
	for _, v := range virtual {
		byName[strings.ToLower(filepath.Base(v))] = v
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if !dropAbsolute(p) {
			if v, ok := byName[strings.ToLower(filepath.Base(strings.ReplaceAll(p, "/", `\`)))]; ok {
				p = v
			}
		}
		out = append(out, p)
	}
	return out
}

// droppedVirtualFiles writes the virtual files of data to a new temporary
// folder and returns their paths: the top-level entries, folders holding
// what is under them.
func droppedVirtualFiles(data uintptr) []string {
	desc, err := oleDataBytes(data, uint16(registerClipboardFormat("FileGroupDescriptorW")))
	if err != nil || len(desc) < 4 {
		return nil
	}
	n := int(binary.LittleEndian.Uint32(desc))
	if n <= 0 || n > 4096 || len(desc) < 4+n*fileDescriptorSize {
		return nil
	}
	dir, err := os.MkdirTemp("", "mygo-drop-")
	if err != nil {
		return nil
	}
	contents := uint16(registerClipboardFormat("FileContents"))
	var top []string
	seen := map[string]bool{}
	for i := 0; i < n; i++ {
		d := desc[4+i*fileDescriptorSize : 4+(i+1)*fileDescriptorSize]
		u := make([]uint16, 260)
		for k := range u {
			u[k] = binary.LittleEndian.Uint16(d[fileDescriptorName+k*2:])
		}
		name := filepath.Clean(strings.ReplaceAll(syscall.UTF16ToString(u), "/", `\`))
		if name == "." || name == "" || filepath.IsAbs(name) || filepath.VolumeName(name) != "" ||
			name == ".." || strings.HasPrefix(name, `..\`) {
			continue
		}
		path := filepath.Join(dir, name)
		if binary.LittleEndian.Uint32(d[fileDescriptorAttr:])&fileAttrDirectory != 0 {
			if os.MkdirAll(path, 0o755) != nil {
				continue
			}
		} else {
			if os.MkdirAll(filepath.Dir(path), 0o755) != nil || !writeFileContents(data, contents, i, path, descriptorSize(d)) {
				continue
			}
		}
		first := filepath.Join(dir, strings.SplitN(name, `\`, 2)[0])
		if !seen[first] {
			seen[first] = true
			top = append(top, first)
		}
	}
	return top
}

// descriptorSize is a FILEDESCRIPTORW's file size, -1 when it gives none
// (FD_FILESIZE unset).
func descriptorSize(d []byte) int64 {
	if binary.LittleEndian.Uint32(d)&0x40 == 0 {
		return -1
	}
	return int64(binary.LittleEndian.Uint32(d[64:]))<<32 | int64(binary.LittleEndian.Uint32(d[68:]))
}

// writeFileContents writes FileContents item i of data to path.
func writeFileContents(data uintptr, format uint16, i int, path string, want int64) bool {
	fe := formatEtc{Format: format, Aspect: dvaspectContent, Index: int32(i), Tymed: tymedHGlobal | tymedStream}
	var m stgMedium
	if failed(comCall(data, dataGetData, uintptr(unsafe.Pointer(&fe)), uintptr(unsafe.Pointer(&m)))) {
		return false
	}
	defer procReleaseStgMedium.Call(uintptr(unsafe.Pointer(&m)))
	f, err := os.Create(path)
	if err != nil {
		return false
	}
	ok := false
	switch {
	case m.Tymed == tymedStream && m.Handle != 0:
		comCall(m.Handle, 5, 0, 0, 0) // IStream::Seek(0, STREAM_SEEK_SET), where it can
		buf := make([]byte, 256<<10)
		ok = true
		for {
			var n uint32
			hr := comCall(m.Handle, 3, uintptr(unsafe.Pointer(&buf[0])), uintptr(len(buf)), uintptr(unsafe.Pointer(&n)))
			if failed(hr) || n > uint32(len(buf)) {
				ok = false
				break
			}
			if _, err := f.Write(buf[:n]); err != nil {
				ok = false
				break
			}
			if n == 0 || hr == sFalse {
				break
			}
		}
	case m.Tymed == tymedHGlobal && m.Handle != 0:
		p, _, _ := procGlobalLock.Call(m.Handle)
		if p != 0 {
			size, _, _ := procGlobalSize.Call(m.Handle)
			if want >= 0 && uint64(want) < uint64(size) {
				size = uintptr(want) // GlobalSize rounds up
			}
			_, err := f.Write(unsafe.Slice((*byte)(native(p)), size))
			procGlobalUnlock.Call(m.Handle)
			ok = err == nil
		}
	}
	if f.Close() != nil {
		ok = false
	}
	if !ok {
		os.Remove(path)
	}
	return ok
}
