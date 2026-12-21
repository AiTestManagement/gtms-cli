package fileguard

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestInspectPlain_PlainRegularFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "f.yaml")
	if err := os.WriteFile(p, []byte("x: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	ok, err := InspectPlain(p)
	if err != nil || !ok {
		t.Fatalf("plain regular file: ok=%v err=%v", ok, err)
	}
}

func TestInspectPlain_Missing(t *testing.T) {
	ok, err := InspectPlain(filepath.Join(t.TempDir(), "nope.yaml"))
	if err != nil {
		t.Fatalf("missing file should not error: %v", err)
	}
	if ok {
		t.Fatal("missing file should report ok=false")
	}
}

func TestInspectPlain_Directory(t *testing.T) {
	d := filepath.Join(t.TempDir(), "sub")
	if err := os.Mkdir(d, 0755); err != nil {
		t.Fatal(err)
	}
	ok, err := InspectPlain(d)
	if ok {
		t.Fatal("a directory is not a plain regular file")
	}
	np, is := AsNotPlain(err)
	if !is || np.Reason != ReasonNotRegular {
		t.Fatalf("want ReasonNotRegular, got %v (%T)", err, err)
	}
}

// ENH-265 Decision 5/9: a symbolic link is refused on both platforms. On Windows a
// junction is reported as a symlink by os.Lstat; symlink creation may need
// privilege, so the test skips when it cannot create one.
func TestInspectPlain_Symlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "target.yaml")
	if err := os.WriteFile(target, []byte("x: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dir, "link.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("cannot create a symlink on this platform/privilege: %v", err)
	}
	ok, err := InspectPlain(link)
	if ok {
		t.Fatal("a symbolic link is not a plain regular file")
	}
	np, is := AsNotPlain(err)
	if !is || np.Reason != ReasonIsLink {
		t.Fatalf("want ReasonIsLink, got %v (%T)", err, err)
	}
}

// ENH-265 Decision 5/9: a file with more than one hard link is refused.
func TestInspectPlain_HardLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		// os.Link on Windows needs the file on an NTFS volume and may be flaky in
		// CI temp; the Windows hard-link path is still exercised by the by-handle
		// NumberOfLinks query. Skip creation here when it fails.
	}
	dir := t.TempDir()
	a := filepath.Join(dir, "a.yaml")
	b := filepath.Join(dir, "b.yaml")
	if err := os.WriteFile(a, []byte("x: 1\n"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(a, b); err != nil {
		t.Skipf("cannot create a hard link on this platform: %v", err)
	}
	ok, err := InspectPlain(a)
	if ok {
		t.Fatal("a hard-linked file is not a plain single-link regular file")
	}
	np, is := AsNotPlain(err)
	if !is || np.Reason != ReasonHardLinked {
		t.Fatalf("want ReasonHardLinked, got %v (%T)", err, err)
	}
}

// ENH-265 CODEX-001: NoLinkedAncestor accepts an ordinary chain and rejects a
// linked folder between the target and the project root.
func TestNoLinkedAncestor_OrdinaryChainOK(t *testing.T) {
	root := t.TempDir()
	execDir := filepath.Join(root, "gtms", "execution")
	if err := os.MkdirAll(execDir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := NoLinkedAncestor(root, execDir); err != nil {
		t.Fatalf("an ordinary chain should be accepted, got %v", err)
	}
	// A not-yet-created leaf is also fine.
	if err := NoLinkedAncestor(root, filepath.Join(root, "gtms", "execution", "sub")); err != nil {
		t.Fatalf("a missing leaf should be accepted, got %v", err)
	}
}

func TestNoLinkedAncestor_LinkedLeafRejected(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "gtms"), 0755); err != nil {
		t.Fatal(err)
	}
	execDir := filepath.Join(root, "gtms", "execution")
	external := t.TempDir()
	if err := os.Symlink(external, execDir); err != nil {
		t.Skipf("cannot create a directory symlink on this platform/privilege: %v", err)
	}
	err := NoLinkedAncestor(root, execDir)
	np, is := AsNotPlain(err)
	if !is || np.Reason != ReasonIsLink {
		t.Fatalf("a linked execution dir must be rejected as a link, got %v (%T)", err, err)
	}
}

func TestNoLinkedAncestor_LinkedParentRejected(t *testing.T) {
	root := t.TempDir()
	external := t.TempDir()
	// Make gtms itself a symlink; gtms/execution lives under it.
	if err := os.Symlink(external, filepath.Join(root, "gtms")); err != nil {
		t.Skipf("cannot create a directory symlink on this platform/privilege: %v", err)
	}
	execDir := filepath.Join(root, "gtms", "execution")
	err := NoLinkedAncestor(root, execDir)
	np, is := AsNotPlain(err)
	if !is || np.Reason != ReasonIsLink {
		t.Fatalf("a linked parent of the execution dir must be rejected, got %v (%T)", err, err)
	}
}
