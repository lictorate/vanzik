package policy

// Tests for FileWatcher.reload, driven synchronously so no result depends on
// event delivery or timing, and for readWithRetry, the transient-read
// resilience that lets an atomic-replace edit racing the reload (notably a
// Windows ERROR_SHARING_VIOLATION after MoveFileEx) self-heal instead of
// silently dropping the policy change. See watcher.go.

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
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

// TestReload_RepeatedFailureIsLoggedOnce: the periodic read meets the same
// broken file on every interval, and must report it once.
func TestReload_RepeatedFailureIsLoggedOnce(t *testing.T) {
	var logged bytes.Buffer
	out := log.Writer()
	log.SetOutput(&logged)
	defer log.SetOutput(out)

	h := newReloadHarness(t)
	reports := 0
	step := func(name string, wantReports int) {
		t.Helper()
		for range 3 {
			h.reload()
		}
		reports += wantReports
		if got := strings.Count(logged.String(), "Policy reload failed"); got != reports {
			t.Fatalf("%s: %d failures logged in total, want %d:\n%s", name, got, reports, &logged)
		}
	}
	const malformed = "not: valid: yaml: ["

	writePolicyFile(t, h.path, malformed)
	step("malformed", 1)
	writePolicyFile(t, h.path, "name: \"no version field\"\n")
	step("another failure", 1)
	writePolicyFile(t, h.path, minPolicyYAML)
	step("policy in force restored", 0)
	writePolicyFile(t, h.path, malformed)
	step("malformed again", 1)
	h.wantFired(t, "no new valid policy yet")
	writePolicyFile(t, h.path, alternatePolicyYAML)
	step("valid replacement", 0)
	h.wantFired(t, "valid replacement", "test-updated")
	writePolicyFile(t, h.path, malformed)
	step("malformed after a reload", 1)

	// A path that exists but can't be read as a file.
	if err := os.Remove(h.path); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(h.path, 0700); err != nil {
		t.Fatal(err)
	}
	step("unreadable", 1)
	if err := os.Remove(h.path); err != nil {
		t.Fatal(err)
	}
	step("missing", 0)
	writePolicyFile(t, h.path, namedPolicyYAML("back"))
	step("readable again", 0)
	h.wantFired(t, "readable again", "test-updated", "back")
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

// TestWatchLoops_ReloadAndStop runs each watch loop on its own: all must
// pick up a replacement that keeps the loaded file's mtime, and all must
// return once the watcher is closed. "events only" has no periodic read, so
// there a reload can come only from fsnotify.
func TestWatchLoops_ReloadAndStop(t *testing.T) {
	withNotify := func(loop func(*FileWatcher, *fsnotify.Watcher)) func(*testing.T, *FileWatcher) {
		return func(t *testing.T, w *FileWatcher) {
			notify, err := fsnotify.NewWatcher()
			if err != nil {
				t.Errorf("fsnotify.NewWatcher: %v", err)
				return
			}
			if err := notify.Add(filepath.Dir(w.path)); err != nil {
				t.Errorf("notify.Add: %v", err)
			}
			loop(w, notify)
		}
	}
	loops := map[string]func(*testing.T, *FileWatcher){
		"poll":     func(_ *testing.T, w *FileWatcher) { w.poll() },
		"fsnotify": withNotify((*FileWatcher).watchFS),
		"events only": withNotify(func(w *FileWatcher, notify *fsnotify.Watcher) {
			defer notify.Close()
			w.handleEvents(notify.Events, notify.Errors, nil)
		}),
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
// read shows up as a callback. There is no periodic read here, which would
// find that change. The channel is unbuffered: once a send returns, the loop
// has finished with the event before it.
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
	go w.handleEvents(events, errs, nil)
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

// loopHarness runs handleEvents with events and ticks that the test sends. The
// channels are unbuffered: once a send returns, the loop has finished with
// whatever it received before.
type loopHarness struct {
	*FileWatcher
	path   string
	events chan fsnotify.Event
	ticks  chan time.Time
	fired  chan *Policy
	exited chan struct{}
}

func startLoop(t *testing.T, path string) *loopHarness {
	t.Helper()
	applied, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	h := &loopHarness{
		path:   path,
		events: make(chan fsnotify.Event),
		ticks:  make(chan time.Time),
		fired:  make(chan *Policy, 16),
		exited: make(chan struct{}),
	}
	h.FileWatcher = &FileWatcher{
		path:     path,
		callback: func(p *Policy) { h.fired <- p },
		applied:  applied,
		done:     make(chan struct{}),
	}
	go func() {
		defer close(h.exited)
		h.handleEvents(h.events, make(chan error), h.ticks)
	}()
	t.Cleanup(h.Close)
	h.settle()
	return h
}

// settle returns once the loop has finished with everything sent before. The
// event is for a file that is not the policy, so it causes no read itself.
func (h *loopHarness) settle() {
	h.events <- fsnotify.Event{Name: filepath.Join(filepath.Dir(h.path), "unrelated"), Op: fsnotify.Create}
}

// tick makes the periodic read due.
func (h *loopHarness) tick(t *testing.T) {
	t.Helper()
	select {
	case h.ticks <- time.Time{}:
	case <-time.After(5 * time.Second):
		t.Fatal("the loop did not take a tick within 5s")
	}
}

func (h *loopHarness) wantFired(t *testing.T, step string, want ...string) {
	t.Helper()
	h.settle()
	var got []string
	for len(h.fired) > 0 {
		got = append(got, (<-h.fired).Name)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("%s: callbacks = %q, want %q", step, got, want)
	}
}

func symlinkOrSkip(t *testing.T, target, name string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), name); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("creating symlinks needs a privilege here: %v", err)
		}
		t.Fatal(err)
	}
}

// TestHandleEvents_ChangeWithoutEvent: a change that produced no event must be
// found by the next periodic read. The layouts are ones where an fsnotify
// backend really stays silent.
func TestHandleEvents_ChangeWithoutEvent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		setup  func(t *testing.T, dir, path string)
		change func(t *testing.T, dir, path string)
	}{
		{"replacement",
			func(t *testing.T, _, path string) { writePolicyFile(t, path, minPolicyYAML) },
			func(t *testing.T, _, path string) { writePolicyFile(t, path, namedPolicyYAML("new")) }},
		{"symlink swap",
			func(t *testing.T, dir, path string) {
				for v, body := range map[string]string{"v1": minPolicyYAML, "v2": namedPolicyYAML("new")} {
					if err := os.Mkdir(filepath.Join(dir, v), 0700); err != nil {
						t.Fatal(err)
					}
					writePolicyFile(t, filepath.Join(dir, v, "policy.yaml"), body)
				}
				symlinkOrSkip(t, "v1", filepath.Join(dir, "..data"))
				symlinkOrSkip(t, "..data/policy.yaml", path)
			},
			func(t *testing.T, dir, _ string) {
				if err := os.Remove(filepath.Join(dir, "..data")); err != nil {
					t.Fatal(err)
				}
				symlinkOrSkip(t, "v2", filepath.Join(dir, "..data"))
			}},
		{"link into another directory",
			func(t *testing.T, dir, path string) {
				if err := os.Mkdir(filepath.Join(dir, "elsewhere"), 0700); err != nil {
					t.Fatal(err)
				}
				writePolicyFile(t, filepath.Join(dir, "elsewhere", "live.yaml"), minPolicyYAML)
				symlinkOrSkip(t, "elsewhere/live.yaml", path)
			},
			func(t *testing.T, dir, _ string) {
				writePolicyFile(t, filepath.Join(dir, "elsewhere", "live.yaml"), namedPolicyYAML("new"))
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "policy.yaml")
			tc.setup(t, dir, path)
			h := startLoop(t, path)

			tc.change(t, dir, path)
			h.wantFired(t, "no event, no tick")
			h.tick(t)
			h.wantFired(t, "tick", "new")
			h.tick(t)
			h.wantFired(t, "second tick")
		})
	}
}

// TestHandleEvents_LastOfRapidReplacementsWithoutEvent: on macOS the last
// replacement of a burst can land before the one it replaces is watched, so
// only the earlier one has an event.
func TestHandleEvents_LastOfRapidReplacementsWithoutEvent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	h := startLoop(t, path)

	writePolicyFile(t, path, namedPolicyYAML("first"))
	h.events <- fsnotify.Event{Name: path, Op: fsnotify.Create}
	h.wantFired(t, "event, without a tick", "first")

	writePolicyFile(t, path, namedPolicyYAML("last"))
	h.wantFired(t, "no event for the last one")
	h.tick(t)
	h.wantFired(t, "tick", "last")
}

func TestHandleEvents_TicksWithUnchangedContent(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	h := startLoop(t, path)

	for _, mtime := range []time.Time{{}, time.Now().Add(time.Hour), time.Now().Add(-time.Hour)} {
		h.tick(t)
		replacePolicyFile(t, path, minPolicyYAML, mtime)
		h.tick(t)
	}
	h.wantFired(t, "same content")
}

func TestHandleEvents_MalformedThenRecoversOnTicks(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	h := startLoop(t, path)
	ticks := func() { h.tick(t); h.tick(t) }

	writePolicyFile(t, path, "not: valid: yaml: [")
	ticks()
	h.wantFired(t, "malformed")
	writePolicyFile(t, path, minPolicyYAML)
	ticks()
	h.wantFired(t, "policy in force restored")
	writePolicyFile(t, path, "not: valid: yaml: [")
	ticks()
	writePolicyFile(t, path, alternatePolicyYAML)
	ticks()
	h.wantFired(t, "valid replacement", "test-updated")
}

// TestHandleEvents_InitialRead: with neither an event nor a tick, the loop
// still has to find an edit made before the watch started.
func TestHandleEvents_InitialRead(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, alternatePolicyYAML)
	ch := make(chan *Policy, 1)
	w := &FileWatcher{
		path:     path,
		callback: func(p *Policy) { ch <- p },
		applied:  []byte(minPolicyYAML),
		done:     make(chan struct{}),
	}
	defer w.Close()
	go w.handleEvents(nil, nil, nil)
	if pol := waitForReload(t, ch, 5*time.Second); pol.Name != "test-updated" {
		t.Errorf("callback received name=%q, want %q", pol.Name, "test-updated")
	}
}

// TestHandleEvents_SerializesAndStops floods the loop with events and ticks
// while the file changes. calls is deliberately unsynchronized: overlapping
// callbacks are a data race for the race detector to report. After Close the
// loop must return although ticks keep coming, and must not call back again.
func TestHandleEvents_SerializesAndStops(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policy.yaml")
	writePolicyFile(t, path, minPolicyYAML)
	calls := 0
	w := &FileWatcher{
		path:     path,
		callback: func(*Policy) { calls++ },
		applied:  []byte(minPolicyYAML),
		done:     make(chan struct{}),
	}
	events, tick := make(chan fsnotify.Event), make(chan time.Time)
	exited, stop := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(exited)
		w.handleEvents(events, nil, tick)
	}()
	var senders sync.WaitGroup
	senders.Go(func() {
		for {
			select {
			case tick <- time.Time{}:
			case <-stop:
				return
			}
		}
	})
	senders.Go(func() {
		for {
			select {
			case events <- fsnotify.Event{Name: path, Op: fsnotify.Write}:
			case <-stop:
				return
			}
		}
	})
	defer senders.Wait()
	defer close(stop)

	for i := range 20 {
		writePolicyFile(t, path, namedPolicyYAML(fmt.Sprintf("v%d", i)))
	}
	w.Close()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("loop still running 5s after Close")
	}
	atExit := calls
	writePolicyFile(t, path, alternatePolicyYAML)
	w.reload() // a tick that was already due when Close ran
	if calls != atExit {
		t.Errorf("%d callbacks after Close", calls-atExit)
	}
}

// TestSameDir: directories are compared by identity, not by how the path to
// them is spelled. An unclean path is a second spelling on every platform.
func TestSameDir(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a", "b"} {
		if err := os.Mkdir(filepath.Join(dir, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	respelled := b + string(filepath.Separator) + ".." + string(filepath.Separator) + "a"
	for _, tc := range []struct {
		name, a, b string
		want       bool
	}{
		{"same path", a, a, true},
		{"another spelling", a, respelled, true},
		{"sibling", a, b, false},
		{"parent", a, dir, false},
		{"first missing", filepath.Join(dir, "none"), a, false},
		{"second missing", a, filepath.Join(dir, "none"), false},
	} {
		if got := sameDir(tc.a, tc.b); got != tc.want {
			t.Errorf("%s: sameDir(%q, %q) = %v, want %v", tc.name, tc.a, tc.b, got, tc.want)
		}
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
