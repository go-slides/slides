package gitinfo

import (
	"encoding/binary"
	"strings"
)

// checkIndexHeader refuses an index file that cannot be what its header says
// before a decoder is given it (gitformat-index(5): "DIRC", a version 2, 3 or 4,
// a 32-bit entry count, each entry at least 62 bytes plus a name and a NUL, and a
// 20-byte checksum last). A count the file is too short to hold, or above
// MaxEntries, is refused here, so that no decoder allocates for a lie.
func checkIndexHeader(b []byte) error {
	if len(b) > MaxIndexBytes {
		return errf("git.limit", "git: the index is larger than %d bytes", MaxIndexBytes)
	}
	if len(b) < 12+20 || string(b[:4]) != "DIRC" {
		return errf("git.unreadable", "git: the index is not a git index file")
	}
	switch v := binary.BigEndian.Uint32(b[4:8]); v {
	case 2, 3, 4:
	default:
		return errf("git.unreadable", "git: the index is of version %d, not 2, 3 or 4", v)
	}
	n := binary.BigEndian.Uint32(b[8:12])
	if int64(n) > int64(MaxEntries) {
		return errf("git.limit", "git: the index lists more than %d paths", MaxEntries)
	}
	// 62 bytes of stat data, flags and hash, and at least one byte of name, the
	// smallest entry of any version (version 4 drops the NUL padding).
	if uint64(n)*63 > uint64(len(b)) {
		return errf("git.unreadable", "git: the index claims %d entries but is only %d bytes", n, len(b))
	}
	return nil
}

// safePath reports whether an index path may be opened below the worktree:
// relative, no empty, "." or ".." component, no .git component (git refuses
// those too), no backslash or NUL.
func safePath(name string) bool {
	if strings.ContainsAny(name, "\x00\\") {
		return false
	}
	for _, c := range strings.Split(name, "/") {
		switch {
		case c == "", c == ".", c == "..":
			return false
		case strings.EqualFold(c, ".git"):
			return false
		}
	}
	return true
}
