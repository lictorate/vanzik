package policy

// Tests for FileWatcher.reload, driven synchronously so no result depends on
// event delivery or timing, and for readWithRetry, the transient-read
// resilience that lets an atomic-replace edit racing the reload (notably a
// Windows ERROR_SHARING_VIOLATION after MoveFileEx) self-heal instead of
// silently dropping the policy change. See watcher.go.

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

// reloadHarness is a FileWatcher with no goroutine: the test calls reload
// itself, so each step has finished before the next one starts.
type reloadHarness struct {
	*FileWatcher
	path  string
	fired []string // names of the policies the callback received
}

func newReloadHarness(t *testing.T) *reloadHarness {
	t.Helper()
	h := &reloadHarness{path: filepath.Join(t.TempDir(), "policy.yaml")}
	writePolicyFile(t, h.path, minPolicyYAML)
	h.FileWatcher = &FileWatcher{
		path:     h.path,
		callback: func(p *Policy) { h.fired = append(h.fired, p.Name) },
		applied:  []byte(minPolicyYAML),
		done:     make(chan struct{}),
	}
	return h
}

func (h *reloadHarness) wantFired(t *testing.T, step string, want ...string) {
	t.Helper()
	if !slices.Equal(h.fired, want) {
		t.Fatalf("%s: callbacks = %q, want %q", step, h.fired, want)
	}
}

func TestReload_MalformedKeepsLastGoodThenRecovers(t *testing.T) {
	h := newReloadHarness(t)
	loaded := modTimeOf(t, h.path)

	replacePolicyFile(t, h.path, "not: valid: yaml: [", loaded)
	h.reload()
	h.wantFired(t, "malformed YAML")
	replacePolicyFile(t, h.path, "name: \"no version field\"\n", loaded)
	h.reload()
	h.wantFired(t, "invalid policy")

	// Going back to the policy still in force is not a change.
	replacePolicyFile(t, h.path, minPolicyYAML, loaded)
	h.reload()
	h.wantFired(t, "original restored")

	replacePolicyFile(t, h.path, "not: valid: yaml: [", loaded)
	h.reload()
	replacePolicyFile(t, h.path, alternatePolicyYAML, loaded)
	h.reload()
	h.wantFired(t, "valid replacement", "test-updated")
}

func TestReload_UnchangedContentDoesNotFire(t *testing.T) {
	h := newReloadHarness(t)
	for _, offset := range []time.Duration{0, time.Hour, -time.Hour} {
		replacePolicyFile(t, h.path, minPolicyYAML, time.Now().Add(offset))
		h.reload()
	}
	h.wantFired(t, "same bytes, other mtimes")

	replacePolicyFile(t, h.path, alternatePolicyYAML, time.Time{})
	h.reload()
	h.reload()
	h.wantFired(t, "one change, two events", "test-updated")
}

func TestReload_MissingFileThenReplaced(t *testing.T) {
	h := newReloadHarness(t)
	if err := os.Remove(h.path); err != nil {
		t.Fatal(err)
	}
	h.reload()
	h.wantFired(t, "file missing")
	writePolicyFile(t, h.path, alternatePolicyYAML)
	h.reload()
	h.wantFired(t, "file back", "test-updated")
}

func TestReload_NoCallbackAfterClose(t *testing.T) {
	h := newReloadHarness(t)
	h.Close()
	writePolicyFile(t, h.path, alternatePolicyYAML)
	h.reload() // an event that was already queued when Close ran
	h.wantFired(t, "after Close")
}

// TestWatchLoops_ReloadAndStop runs each watch loop on its own: both must
// pick up a replacement that keeps the loaded file's mtime, and both must
// return once the watcher is closed.
func TestWatchLoops_ReloadAndStop(t *testing.T) {
	loops := map[string]func(*testing.T, *FileWatcher){
		"poll": func(_ *testing.T, w *FileWatcher) { w.poll() },
		"fsnotify": func(t *testing.T, w *FileWatcher) {
			notify, err := fsnotify.NewWatcher()
			if err != nil {
				t.Errorf("fsnotify.NewWatcher: %v", err)
				return
			}
			if err := notify.Add(filepath.Dir(w.path)); err != nil {
				t.Errorf("notify.Add: %v", err)
			}
			w.watchFS(notify)
		},
	}
	for name, loop := range loops {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "policy.yaml")
			writePolicyFile(t, path, minPolicyYAML)
			ch := make(chan *Policy, 4)
			w := &FileWatcher{
				path:     path,
				callback: func(p *Policy) { ch <- p },
				applied:  []byte(minPolicyYAML),
				done:     make(chan struct{}),
			}
			exited := make(chan struct{})
			go func() {
				defer close(exited)
				loop(t, w)
			}()

			replacePolicyFile(t, path, alternatePolicyYAML, modTimeOf(t, path))
			if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "test-updated" {
				t.Errorf("callback received name=%q, want %q", pol.Name, "test-updated")
			}
			w.Close()
			select {
			case <-exited:
			case <-time.After(5 * time.Second):
				t.Fatal("watch loop still running 5s after Close")
			}
		})
	}
}

// TestHandleEvents_IgnoresUnrelatedFiles: only events for the policy's own
// entries may read it. The file changes without an event of its own, so any
// read shows up as a callback. The channel is unbuffered: once a send
// returns, the loop has finished with the event before it.
func TestHandleEvents_IgnoresUnrelatedFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	ch := make(chan *Policy, 4)
	w := &FileWatcher{
		path:     path,
		callback: func(p *Policy) { ch <- p },
		applied:  []byte(minPolicyYAML),
		done:     make(chan struct{}),
	}
	defer w.Close()
	events, errs := make(chan fsnotify.Event), make(chan error)
	go w.handleEvents(events, errs)
	send := func(name string, op fsnotify.Op) {
		events <- fsnotify.Event{Name: filepath.Join(filepath.Dir(path), name), Op: op}
	}

	send("first.txt", fsnotify.Create) // the initial read is done once this returns
	writePolicyFile(t, path, namedPolicyYAML("edit-1"))
	for _, name := range []string{"audit.jsonl", "policy.yaml.writing", "..data", "4913"} {
		for _, op := range []fsnotify.Op{fsnotify.Create, fsnotify.Write, fsnotify.Rename, fsnotify.Chmod} {
			send(name, op)
		}
	}
	send("last.txt", fsnotify.Create)
	if len(ch) != 0 {
		t.Fatalf("an unrelated file's event read the policy (callback %q)", (<-ch).Name)
	}

	send("policy.yaml", fsnotify.Create)
	if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "edit-1" {
		t.Errorf("after the policy's own event: callback %q, want %q", pol.Name, "edit-1")
	}
	// Dropped events may have included the policy's.
	writePolicyFile(t, path, namedPolicyYAML("edit-2"))
	errs <- fsnotify.ErrEventOverflow
	if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "edit-2" {
		t.Errorf("after an overflow: callback %q, want %q", pol.Name, "edit-2")
	}
}

// TestPolicyEntries covers the layouts a policy path can take through its
// directory. Entries in other directories have no events here, so they are
// never listed.
func TestPolicyEntries(t *testing.T) {
	const f = "policy.yaml"
	for _, tc := range []struct {
		name  string
		links map[string]string // link -> target; DIR stands for the watched directory
		files []string
		want  []string
	}{
		{"plain file", nil, []string{f, "other.yaml"}, []string{f}},
		{"missing file", nil, nil, []string{f}},
		{"ConfigMap", map[string]string{f: "..data/" + f, "..data": "..2026_12_22"},
			[]string{"..2026_12_22/" + f, "..2026_12_21/" + f}, []string{f, "..data", "..2026_12_22"}},
		{"link to a sibling", map[string]string{f: "live", "live": "v2.yaml", "old": "v1.yaml"},
			[]string{"v1.yaml", "v2.yaml"}, []string{f, "live", "v2.yaml"}},
		{"through a real directory", map[string]string{f: "current/" + f}, []string{"current/" + f}, []string{f, "current"}},
		{"absolute target", map[string]string{f: "DIR/current/" + f, "current": "DIR/v1"},
			[]string{"v1/" + f}, []string{f, "current", "v1"}},
		{"out and back in", map[string]string{f: "sub/../live/" + f, "live": "v1"},
			[]string{"sub/x", "v1/" + f}, []string{f, "sub", "live", "v1"}},
		{"link replaced, target not there yet", map[string]string{f: "..data/" + f}, nil, []string{f, "..data"}},
		{"cycle", map[string]string{f: "a", "a": f}, nil, []string{f, "a"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			for _, name := range tc.files {
				p := filepath.Join(dir, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(p), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, nil, 0600); err != nil {
					t.Fatal(err)
				}
			}
			for name, target := range tc.links {
				target = filepath.FromSlash(strings.Replace(target, "DIR", dir, 1))
				if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
					if runtime.GOOS == "windows" {
						t.Skipf("creating symlinks needs a privilege here: %v", err)
					}
					t.Fatal(err)
				}
			}
			var got []string
			for name := range policyEntries(filepath.Join(dir, f)) {
				got = append(got, name)
			}
			slices.Sort(got)
			slices.Sort(tc.want)
			if !slices.Equal(got, tc.want) {
				t.Errorf("policyEntries = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestWatchFile_PathInAnotherCase: on a case-insensitive filesystem the path
// can be spelled differently from the file, and events carry the file's name.
func TestWatchFile_PathInAnotherCase(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	other := filepath.Join(dir, "Policy.YAML")
	if _, err := os.Stat(other); err != nil {
		t.Skip("case-sensitive filesystem")
	}
	ch := make(chan *Policy, 4)
	w, err := WatchFile(other, func(p *Policy) { ch <- p })
	if err != nil {
		t.Fatal(err)
	}
	defer w.Close()
	for _, name := range []string{"one", "two"} { // the first may be found by the initial read
		if err := os.WriteFile(path, []byte(namedPolicyYAML(name)), 0600); err != nil {
			t.Fatal(err)
		}
		for waitForReload(t, ch, 5*time.Second).Name != name {
		}
	}
}

// TestWatchFileFrom_EditBeforeWatchStarts: an edit between the caller's read
// and the start of the watch leaves no event behind, so the watcher has to
// compare against what the caller read.
func TestWatchFileFrom_EditBeforeWatchStarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, alternatePolicyYAML)

	ch := make(chan *Policy, 4)
	w := watchFileFrom(path, []byte(minPolicyYAML), func(p *Policy) { ch <- p })
	defer w.Close()
	if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "test-updated" {
		t.Errorf("callback received name=%q, want %q", pol.Name, "test-updated")
	}
}

// changeOnWatchProvider swaps its policy while Watch registers, the way a
// file reload can land during engine construction.
type changeOnWatchProvider struct {
	*StaticPolicyProvider
	next *Policy
}

func (p changeOnWatchProvider) Watch(tenantID string, cb func(*Policy)) (func(), error) {
	p.UpdatePolicy(p.next)
	return p.StaticPolicyProvider.Watch(tenantID, cb)
}

func TestNewEngine_PolicyChangeDuringConstruction(t *testing.T) {
	prov := changeOnWatchProvider{
		StaticPolicyProvider: NewStaticPolicyProvider(&Policy{Version: "1", Name: "old"}),
		next:                 &Policy{Version: "1", Name: "new"},
	}
	defer prov.Close()
	eng, err := NewEngine(prov)
	if err != nil {
		t.Fatalf("NewEngine: %v", err)
	}
	defer eng.Close()
	pol, err := eng.PolicyForTenant(LocalTenantID)
	if err != nil {
		t.Fatal(err)
	}
	if pol.Name != "new" {
		t.Errorf("engine enforces %q, want %q", pol.Name, "new")
	}
}

func TestReadWithRetry(t *testing.T) {
	dir := t.TempDir()

	// Happy path: the exact bytes, on the first attempt.
	good := filepath.Join(dir, "good.yaml")
	writePolicyFile(t, good, minPolicyYAML)
	data, err := readWithRetry(good)
	if err != nil || string(data) != minPolicyYAML {
		t.Fatalf("readWithRetry(good) = %q, %v; want the file's content, nil err", data, err)
	}

	// A missing file is retried, then the read error is surfaced after the
	// budget is exhausted.
	_, err = readWithRetry(filepath.Join(dir, "nope.yaml"))
	if err == nil {
		t.Fatal("readWithRetry(missing) must return a read error")
	}
	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("missing-file error should wrap fs.ErrNotExist, got %v", err)
	}
}
