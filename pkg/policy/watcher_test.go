package policy

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// minPolicyYAML is a valid policy that LoadFromFile will accept.
const minPolicyYAML = `version: "1"
name: test
rules:
  - scope: shell
    allow:
      - pattern: "ls *"
`

// alternatePolicyYAML differs from minPolicyYAML so callbacks can tell new
// content from old.
const alternatePolicyYAML = `version: "1"
name: test-updated
rules:
  - scope: shell
    allow:
      - pattern: "echo *"
`

// writePolicyFile writes body to path atomically (write + rename) so an
// in-flight fsnotify watcher sees a single Create event rather than a
// partial write.
func writePolicyFile(t *testing.T, path, body string) {
	t.Helper()
	replacePolicyFile(t, path, body, time.Time{})
}

// replacePolicyFile is writePolicyFile with the replacement's mtime set
// before the rename, so the watcher never sees the file with another one. A
// zero mtime leaves the filesystem's own.
func replacePolicyFile(t *testing.T, path, body string, mtime time.Time) {
	t.Helper()
	tmp := path + ".writing"
	if err := os.WriteFile(tmp, []byte(body), 0600); err != nil {
		t.Fatalf("write tmp: %v", err)
	}
	if !mtime.IsZero() {
		if err := os.Chtimes(tmp, mtime, mtime); err != nil {
			t.Fatalf("os.Chtimes: %v", err)
		}
	}
	// Windows refuses to replace a file while the watcher has it open to
	// read it, so retry there; elsewhere the first attempt succeeds.
	var err error
	for deadline := time.Now().Add(2 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if err = os.Rename(tmp, path); err == nil || runtime.GOOS != "windows" {
			break
		}
	}
	if err != nil {
		t.Fatalf("rename tmp: %v", err)
	}
}

// namedPolicyYAML is a valid policy that callbacks can tell apart by name.
func namedPolicyYAML(name string) string {
	return strings.Replace(minPolicyYAML, "name: test", "name: "+name, 1)
}

// modTimeOf returns path's current modification time.
func modTimeOf(t *testing.T, path string) time.Time {
	t.Helper()
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return info.ModTime()
}

// waitForReload waits up to timeout for a callback on ch and fails the test
// if nothing arrives. The timeout has to accommodate the periodic read
// (DefaultPollInterval = 2s) for changes that produce no fsnotify event.
func waitForReload(t *testing.T, ch <-chan *Policy, timeout time.Duration) *Policy {
	t.Helper()
	select {
	case p := <-ch:
		return p
	case <-time.After(timeout):
		t.Fatalf("timed out after %s waiting for policy reload callback", timeout)
		return nil
	}
}

// TestWatchFile_ReloadsOnWrite: the primary contract — any write that
// changes the content must trigger the callback with the new policy.
func TestWatchFile_ReloadsOnWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(path, []byte(minPolicyYAML), 0600); err != nil {
		t.Fatal(err)
	}

	ch := make(chan *Policy, 4)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	if err := os.WriteFile(path, []byte(alternatePolicyYAML), 0600); err != nil {
		t.Fatal(err)
	}

	// 5s covers a reload by the periodic read (two intervals + slack).
	pol := waitForReload(t, ch, 5*time.Second)
	if pol.Name != "test-updated" {
		t.Errorf("callback received name=%q, want %q", pol.Name, "test-updated")
	}
}

// TestWatchFile_AtomicReplace: editors and `mv tmp target` replace a file
// by swapping inodes. The watcher must notice this: an
// fsnotify.Watcher.Add(path) on the file itself silently orphans after
// such a rename.
func TestWatchFile_AtomicReplace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(path, []byte(minPolicyYAML), 0600); err != nil {
		t.Fatal(err)
	}

	ch := make(chan *Policy, 4)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	writePolicyFile(t, path, alternatePolicyYAML)

	pol := waitForReload(t, ch, 5*time.Second)
	if pol.Name != "test-updated" {
		t.Errorf("atomic-replace callback received name=%q, want %q", pol.Name, "test-updated")
	}
}

// TestWatchFile_ReplacementTimestamps: a replacement with different content
// must load whatever its modification time says. Each case renames a file
// with that exact mtime into place, so the outcome does not depend on the
// filesystem clock or on when the watcher runs.
func TestWatchFile_ReplacementTimestamps(t *testing.T) {
	cases := []struct {
		name   string
		offset time.Duration // replacement mtime relative to the loaded file's
	}{
		{"identical", 0},
		{"earlier", -24 * time.Hour},
		{"later", 24 * time.Hour},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.yaml")
			writePolicyFile(t, path, minPolicyYAML)
			loaded := modTimeOf(t, path)

			ch := make(chan *Policy, 4)
			w, err := WatchFile(path, func(p *Policy) { ch <- p })
			if err != nil {
				t.Fatalf("WatchFile: %v", err)
			}
			defer w.Close()

			replacePolicyFile(t, path, alternatePolicyYAML, loaded.Add(tc.offset))
			if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "test-updated" {
				t.Errorf("callback received name=%q, want %q", pol.Name, "test-updated")
			}
		})
	}
}

// TestWatchFile_FutureTimestampThenNormalSave: a policy stamped in the future
// (a wrong clock, an archive that preserves mtimes) must not block the saves
// that follow it.
func TestWatchFile_FutureTimestampThenNormalSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)

	ch := make(chan *Policy, 4)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	replacePolicyFile(t, path, namedPolicyYAML("future"), time.Now().Add(365*24*time.Hour))
	if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "future" {
		t.Fatalf("callback received name=%q, want %q", pol.Name, "future")
	}
	writePolicyFile(t, path, namedPolicyYAML("normal"))
	if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "normal" {
		t.Errorf("callback received name=%q, want %q", pol.Name, "normal")
	}
}

// TestWatchFile_RapidReplacements: after a burst of replacements that all
// carry one mtime, the policy in force must be the last one written. Reloads
// may skip intermediate versions, but not the final one.
func TestWatchFile_RapidReplacements(t *testing.T) {
	const writes = 50
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	loaded := modTimeOf(t, path)

	ch := make(chan *Policy, writes)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	last := ""
	for i := 0; i < writes; i++ {
		last = fmt.Sprintf("v%d", i)
		replacePolicyFile(t, path, namedPolicyYAML(last), loaded)
	}
	for waitForReload(t, ch, 5*time.Second).Name != last {
	}
}

// TestWatchFile_SymlinkSwap: a mounted Kubernetes ConfigMap updates by
// replacing the ..data link that policy.yaml points through, with no event on
// policy.yaml itself.
func TestWatchFile_SymlinkSwap(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows cannot rename over a directory symlink")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.yaml")
	link := func(target, name string) {
		t.Helper()
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	for _, v := range []string{"v1", "v2", "v3"} {
		if err := os.Mkdir(filepath.Join(dir, v), 0700); err != nil {
			t.Fatal(err)
		}
		writePolicyFile(t, filepath.Join(dir, v, "policy.yaml"), namedPolicyYAML(v))
	}
	link("v1", "..data")
	link(filepath.Join("..data", "policy.yaml"), "policy.yaml")

	ch := make(chan *Policy, 4)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	// The first swap may be picked up by the watcher's initial read; once it
	// has been, only an event can deliver the second.
	for _, v := range []string{"v2", "v3"} {
		link(v, "..data_tmp")
		if err := os.Rename(filepath.Join(dir, "..data_tmp"), filepath.Join(dir, "..data")); err != nil {
			t.Fatal(err)
		}
		if pol := waitForReload(t, ch, 5*time.Second); pol.Name != v {
			t.Fatalf("callback received name=%q, want %q", pol.Name, v)
		}
	}
}

// TestWatchFile_ChangeWithoutEvent: a policy path that links into another
// directory changes with no event in the watched one, so a running watcher
// has to find the change by re-reading the file.
func TestWatchFile_ChangeWithoutEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	target := filepath.Join(t.TempDir(), "live.yaml")
	writePolicyFile(t, target, minPolicyYAML)
	symlinkOrSkip(t, target, path)

	ch := make(chan *Policy, 4)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	// The first change may be picked up by the watcher's initial read.
	for _, name := range []string{"one", "two"} {
		writePolicyFile(t, target, namedPolicyYAML(name))
		if pol := waitForReload(t, ch, 5*time.Second); pol.Name != name {
			t.Fatalf("callback received name=%q, want %q", pol.Name, name)
		}
	}
}

// TestWatchFile_UnchangedContentDoesNotFire: rewriting the same bytes is not
// a policy change. The later real change is the sentinel: the first callback
// must be that one.
func TestWatchFile_UnchangedContentDoesNotFire(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	loaded := modTimeOf(t, path)

	ch := make(chan *Policy, 4)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	replacePolicyFile(t, path, minPolicyYAML, loaded.Add(time.Hour))
	replacePolicyFile(t, path, alternatePolicyYAML, loaded.Add(2*time.Hour))
	if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "test-updated" {
		t.Errorf("first callback received name=%q, want %q", pol.Name, "test-updated")
	}
}

// TestWatchFile_BadYAMLKeepsWatcherAlive: a malformed save should log but
// leave the watcher running, so the next good save is picked up.
func TestWatchFile_BadYAMLKeepsWatcherAlive(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(path, []byte(minPolicyYAML), 0600); err != nil {
		t.Fatal(err)
	}

	ch := make(chan *Policy, 4)
	w, err := WatchFile(path, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	defer w.Close()

	// 1. Save malformed YAML — no callback, no panic.
	if err := os.WriteFile(path, []byte("not: valid: yaml: ["), 0600); err != nil {
		t.Fatal(err)
	}

	select {
	case p := <-ch:
		t.Fatalf("bad YAML must not produce a callback; got %+v", p)
	case <-time.After(500 * time.Millisecond):
		// Expected: reload fails, callback silent.
	}

	// 2. Save good YAML — callback must fire.
	if err := os.WriteFile(path, []byte(alternatePolicyYAML), 0600); err != nil {
		t.Fatal(err)
	}

	pol := waitForReload(t, ch, 5*time.Second)
	if pol.Name != "test-updated" {
		t.Errorf("post-recovery callback name=%q, want %q", pol.Name, "test-updated")
	}
}

// TestFileWatcher_CloseIdempotent: Close must be safe to call more than
// once. A panic here would crash the server on double-shutdown paths.
func TestFileWatcher_CloseIdempotent(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.yaml")
	if err := os.WriteFile(path, []byte(minPolicyYAML), 0600); err != nil {
		t.Fatal(err)
	}
	w, err := WatchFile(path, func(*Policy) {})
	if err != nil {
		t.Fatalf("WatchFile: %v", err)
	}
	w.Close()
	w.Close() // second call must not panic (close of closed chan would)
}

// TestWatchFile_MissingFileReturnsError: a boot-time misconfiguration
// (wrong path) must surface immediately rather than silently starting an
// orphaned watcher goroutine.
func TestWatchFile_MissingFileReturnsError(t *testing.T) {
	dir := t.TempDir()
	_, err := WatchFile(filepath.Join(dir, "does-not-exist.yaml"), func(*Policy) {})
	if err == nil {
		t.Fatal("WatchFile on a missing file must return an error")
	}
}
