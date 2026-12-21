//go:build windows

package fileguard

import (
	"os"

	"golang.org/x/sys/windows"
)

// noFollowInspectFlags opens the object itself, not what a reparse point names.
const noFollowInspectFlags = windows.FILE_FLAG_OPEN_REPARSE_POINT | windows.FILE_FLAG_BACKUP_SEMANTICS

const shareAll = windows.FILE_SHARE_READ | windows.FILE_SHARE_WRITE | windows.FILE_SHARE_DELETE

// inspectRegular opens the object for metadata only (no access rights, share
// everything, no reparse following) and classifies it from the by-handle
// information. Windows has no Nlink on os.FileInfo, so the hard-link count comes
// from GetFileInformationByHandle. A reparse point that os.Lstat reported as a
// plain regular file (for example a cloud-sync placeholder) is accepted; a
// reparse point with no symlink/irregular mode but the reparse attribute set is
// treated as a link. An unreadable count is an inspection failure, never assumed.
func inspectRegular(path string, info os.FileInfo) (Reason, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return "", err
	}
	var bhi windows.ByHandleFileInformation
	h, oerr := windows.CreateFile(p, 0, shareAll, nil, windows.OPEN_EXISTING, noFollowInspectFlags, 0)
	if oerr != nil {
		return "", oerr
	}
	defer windows.CloseHandle(h)
	if gerr := windows.GetFileInformationByHandle(h, &bhi); gerr != nil {
		return "", gerr
	}
	// A reparse point reported as a symlink/junction by os.Lstat is already caught
	// in InspectPlain. Catch a reparse point os.Lstat did not flag as a link but
	// that carries the reparse attribute and a link-like mode.
	if bhi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 &&
		info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 {
		return ReasonIsLink, nil
	}
	if bhi.NumberOfLinks > 1 {
		return ReasonHardLinked, nil
	}
	return "", nil
}
