package policy

import (
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// shortPath returns the 8.3 spelling of an existing path (C:\PROGRA~1).
func shortPath(t *testing.T, path string) string {
	t.Helper()
	long, err := syscall.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]uint16, syscall.MAX_LONG_PATH)
	n, err := syscall.GetShortPathName(long, &buf[0], uint32(len(buf)))
	if err != nil {
		t.Fatal(err)
	}
	return syscall.UTF16ToString(buf[:n])
}

// TestPolicyEntries_ShortPathTarget: a link whose absolute target spells the
// watched directory with 8.3 names still leads through that directory, so its
// entries there must be watched.
func TestPolicyEntries_ShortPathTarget(t *testing.T) {
	// EvalSymlinks also expands short names, so the two spellings differ even
	// where the temporary directory itself is given in short form.
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	short := shortPath(t, dir)
	if strings.EqualFold(short, dir) {
		t.Skipf("the volume of %s has no 8.3 names", dir)
	}
	if !sameDir(short, dir) {
		t.Errorf("sameDir(%q, %q) = false", short, dir)
	}

	writePolicyFile(t, filepath.Join(dir, "live.yaml"), minPolicyYAML)
	symlinkOrSkip(t, filepath.Join(short, "live.yaml"), filepath.Join(dir, "policy.yaml"))
	var got []string
	for name := range policyEntries(filepath.Join(dir, "policy.yaml")) {
		got = append(got, name)
	}
	slices.Sort(got)
	if want := []string{"live.yaml", "policy.yaml"}; !slices.Equal(got, want) {
		t.Errorf("policyEntries = %q, want %q", got, want)
	}
}
