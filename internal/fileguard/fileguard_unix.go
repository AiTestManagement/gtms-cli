//go:build !windows

package fileguard

import (
	"os"
	"syscall"
)

// inspectRegular returns a Reason when a regular file is hard-linked (Nlink > 1),
// else "". On Unix the link count is the Nlink field of the stat_t backing info,
// so no second open is needed. A non-Unix stat (should not happen for a regular
// file on this build) is treated as acceptable.
func inspectRegular(_ string, info os.FileInfo) (Reason, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", nil
	}
	if uint64(st.Nlink) > 1 {
		return ReasonHardLinked, nil
	}
	return "", nil
}
