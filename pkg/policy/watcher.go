package policy

import (
	"bytes"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
)

// DefaultPollInterval is how often the watcher re-reads the policy file.
// fsnotify events make a reload immediate; the periodic read recovers changes
// that produced no event, and is the only mechanism when fsnotify cannot be
// initialised (e.g. inotify exhaustion, unsupported filesystem).
const DefaultPollInterval = 2 * time.Second

// FileWatcher watches a policy file for changes and triggers a callback.
// It reloads on fsnotify events and also re-reads the file every
// DefaultPollInterval, because not every change produces an event: on macOS a
// replacement can land before the new file is watched, and replacing a symlink
// reports nothing; a link into another directory and a change made by another
// host on a network mount report nothing here either. If fsnotify fails to
// initialise, the periodic read works alone.
//
// A change is a change of content. Modification times are not consulted: a
// replacement can carry the loaded file's mtime (timestamps come from a
// coarse clock, and tools preserve them) or an earlier one, and skipping it
// would leave the old policy in force with no sign that it was skipped.
//
// Atomic-replace awareness: editors and `mv` replace a file by unlinking
// and renaming, which invalidates an inotify watch on the path itself.
// The watcher therefore watches the *parent directory* and keeps the events
// for the entries the path passes through there (see policyEntries), so
// `atomic replace` reliably triggers a reload.
type FileWatcher struct {
	path     string
	callback func(*Policy)

	// applied is the exact content of the policy in force: the bytes that
	// last parsed successfully. Only the watch goroutine touches it, and the
	// two fields below, once started.
	applied []byte

	// rejected is the content that last failed to parse, and readErr the last
	// read failure. Both are kept so that the periodic read reports a problem
	// once, not on every interval.
	rejected []byte
	readErr  string

	done chan struct{}
	once sync.Once
}

// WatchFile starts watching a policy file for changes, relative to its
// content at the time of the call. An initial read failure returns an error
// up-front so callers can surface misconfiguration (missing file) at boot;
// transient errors inside the watch goroutine are logged and do not tear the
// watcher down.
func WatchFile(path string, callback func(*Policy)) (*FileWatcher, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return watchFileFrom(path, data, callback), nil
}

// watchFileFrom watches path for content that differs from applied, the bytes
// the caller already has in force.
func watchFileFrom(path string, applied []byte, callback func(*Policy)) *FileWatcher {
	w := &FileWatcher{
		path:     path,
		callback: callback,
		applied:  applied,
		done:     make(chan struct{}),
	}

	// Preferred path: event-driven via fsnotify. Watch the parent dir so
	// atomic-replace rewrites (editor save, `mv tmp policy.yaml`) do not
	// silently leave us watching a dangling inode.
	notify, err := fsnotify.NewWatcher()
	if err == nil {
		if addErr := notify.Add(filepath.Dir(path)); addErr == nil {
			go w.watchFS(notify)
			return w
		} else {
			// Adding the directory failed — close the watcher and fall through
			// to polling. Don't leak the fd.
			_ = notify.Close()
			log.Printf("policy watcher: fsnotify Add(%s) failed (%v); falling back to %s polling",
				filepath.Dir(path), addErr, DefaultPollInterval)
		}
	} else {
		log.Printf("policy watcher: fsnotify unavailable (%v); falling back to %s polling",
			err, DefaultPollInterval)
	}

	go w.poll()
	return w
}

// watchFS is the event-driven path, with the periodic read alongside.
func (w *FileWatcher) watchFS(notify *fsnotify.Watcher) {
	defer notify.Close()
	ticker := time.NewTicker(DefaultPollInterval)
	defer ticker.Stop()
	w.handleEvents(notify.Events, notify.Errors, ticker.C)
}

// handleEvents reloads on events that can change what the policy path reads,
// and on every tick, until the watcher or an fsnotify channel is closed. One
// loop does both, so reloads never overlap. Several events per edit are
// normal; reload ignores the ones that left the content as it was.
func (w *FileWatcher) handleEvents(events <-chan fsnotify.Event, errs <-chan error, tick <-chan time.Time) {
	// Resolve the entries before reading: a link replaced in between is one
	// of them, so its event is still handled. The read itself picks up an
	// edit made between the caller's read and the start of the watch, which
	// produced no event.
	entries := policyEntries(w.path)
	w.reload()

	for {
		select {
		case <-w.done:
			return

		case <-tick:
			// The missed change may have been to a link, so the entries can
			// be out of date too.
			entries = policyEntries(w.path)
			w.reload()

		case ev, ok := <-events:
			if !ok {
				return
			}
			// fsnotify delivers every file in the watched directory; most of
			// them have nothing to do with the policy.
			if !entries[strings.ToLower(filepath.Base(ev.Name))] {
				continue
			}
			// Chmod is included because it can make a file readable that the
			// earlier Create could not open. Remove is not: after an atomic
			// replace, the Create for the new file follows.
			if ev.Op&(fsnotify.Write|fsnotify.Create|fsnotify.Rename|fsnotify.Chmod) == 0 {
				continue
			}
			entries = policyEntries(w.path)
			w.reload()

		case err, ok := <-errs:
			if !ok {
				return
			}
			// fsnotify's Errors channel is advisory; do not tear the watcher
			// down on transient errors. If errors persist, operators will
			// see them in logs and can investigate. An overflow means events
			// were dropped, possibly the policy's, so look at the file.
			log.Printf("policy watcher: fsnotify error: %v", err)
			entries = policyEntries(w.path)
			w.reload()
		}
	}
}

// maxLinks bounds symlink resolution, like the kernel's own limit, so a link
// cycle ends.
const maxLinks = 255

// policyEntries returns the names in path's directory that path passes
// through: its own, and those of the symlinks and directories that following
// it leads through there. A mounted Kubernetes ConfigMap is the common case:
// policy.yaml -> ..data/policy.yaml, ..data -> ..<timestamp>, and an update
// replaces only ..data. Resolution stops at an entry that does not exist,
// which is included, so creating it is noticed.
//
// Names are lower-cased: on Windows and macOS the path may be spelled in
// another case than the file. Elsewhere a file whose name differs only in case
// costs one extra read.
func policyEntries(path string) map[string]bool {
	entries := map[string]bool{strings.ToLower(filepath.Base(path)): true}

	dir, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return entries
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		return entries
	}

	// cur is always free of symlinks, so ".." can be resolved by name.
	cur, rest := dir, []string{filepath.Base(path)}
	for links := 0; len(rest) > 0; {
		name := rest[0]
		rest = rest[1:]
		switch name {
		case "", ".":
			continue
		case "..":
			cur = filepath.Dir(cur)
			continue
		}
		if sameDir(cur, dir) {
			entries[strings.ToLower(name)] = true
		}
		next := filepath.Join(cur, name)
		target, err := os.Readlink(next)
		if err != nil {
			if _, err := os.Lstat(next); err != nil {
				return entries
			}
			cur = next // a file or directory, not a link
			continue
		}
		if links++; links > maxLinks {
			return entries
		}
		if filepath.IsAbs(target) {
			cur = filepath.VolumeName(target) + string(filepath.Separator)
			target = target[len(filepath.VolumeName(target)):]
		}
		rest = append(strings.Split(filepath.ToSlash(target), "/"), rest...)
	}
	return entries
}

// sameDir reports whether two paths name the same directory. The spelling can
// differ: on Windows a link target may use 8.3 short names (RUNNER~1).
func sameDir(a, b string) bool {
	if strings.EqualFold(a, b) {
		return true
	}
	ai, err := os.Stat(a)
	if err != nil {
		return false
	}
	bi, err := os.Stat(b)
	return err == nil && os.SameFile(ai, bi)
}

// poll is the path used when fsnotify is unavailable: the periodic read alone.
func (w *FileWatcher) poll() {
	ticker := time.NewTicker(DefaultPollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-w.done:
			return
		case <-ticker.C:
			w.reload()
		}
	}
}

// reload reads the file, returns early if its content is what is already in
// force, and otherwise parses those same bytes and invokes the callback.
// Parse errors are logged but do not tear the watcher down, and leave applied
// alone: the last good policy stays in force until valid content appears. The
// same failure is logged once until the file reads or parses differently.
func (w *FileWatcher) reload() {
	data, err := readWithRetry(w.path)
	if err != nil {
		// A file that is gone may be mid-replace; a later reload finds it.
		if !errors.Is(err, fs.ErrNotExist) && err.Error() != w.readErr {
			w.readErr = err.Error()
			log.Printf("Policy reload failed: %v", err)
		}
		return
	}
	w.readErr = ""
	if bytes.Equal(data, w.applied) {
		w.rejected = nil
		return
	}
	if w.rejected != nil && bytes.Equal(data, w.rejected) {
		return
	}
	pol, err := parsePolicyBytes(data)
	if err != nil {
		w.rejected = data
		log.Printf("Policy reload failed: %v", err)
		return
	}
	// An event already queued when Close ran must not reach the callback.
	select {
	case <-w.done:
		return
	default:
	}
	w.applied, w.rejected = data, nil
	// safeCallback keeps a panicking callback from killing the watcher
	// goroutine. FilePolicyProvider.onPolicyChange also wraps each
	// consumer; this guards direct WatchFile callers.
	safeCallback(w.callback, pol)
}

// readWithRetry reads the policy file, retrying read errors briefly. The
// motivating case is an atomic-replace edit (write-temp + rename, the pattern
// every editor and `kubectl apply` uses): on Windows the rename's MoveFileEx
// can leave the destination briefly locked, so a reload's open-for-read racing
// it returns ERROR_SHARING_VIOLATION; on any platform the file can momentarily
// vanish mid-replace (ENOENT). Without a retry the failing read is swallowed
// and the change waits for the next event or periodic read.
//
// The retry budget is tiny, spent solely on the rare failure path, and runs on
// the watcher's background goroutine — it never touches the proxy's request
// path, so it cannot affect the <3ms latency budget.
func readWithRetry(path string) ([]byte, error) {
	const maxAttempts = 5
	const backoff = 15 * time.Millisecond

	var err error
	for attempt := 0; attempt < maxAttempts; attempt++ {
		var data []byte
		if data, err = os.ReadFile(path); err == nil {
			return data, nil
		}
		if attempt < maxAttempts-1 {
			time.Sleep(backoff)
		}
	}
	return nil, err
}

// Close stops the file watcher. Safe to call multiple times.
func (w *FileWatcher) Close() {
	w.once.Do(func() { close(w.done) })
}
