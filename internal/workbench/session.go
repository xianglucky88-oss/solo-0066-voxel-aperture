package workbench

import "sync"

// session owns the authoritative current body, the view settings used to
// render it, its undo/redo history and the one open preview. The browser only
// sends parameters; every projection, slice, probe and RAW download reads the
// body here, so an accepted edit changes all of them together.
type session struct {
	mu      sync.Mutex
	current *sample
}

type sample struct {
	body
	view    viewSettings
	version int
	undo    []body
	redo    []body
	// pending is the selector fingerprint captured at preview time. It may
	// confirm exactly once, and any reload, undo, redo or new preview resets it.
	pending string
}

var store = &session{}

func (s *sample) canUndo() bool { return len(s.undo) > 0 }
func (s *sample) canRedo() bool { return len(s.redo) > 0 }

func (s *sample) snapshot() sample {
	clone := *s
	clone.voxels = append([]byte(nil), s.voxels...)
	clone.undo = append([]body(nil), s.undo...)
	clone.redo = append([]body(nil), s.redo...)
	return clone
}

// load installs a posted request as the current sample. A different body is a
// new sample: version 1, empty history. Reloading identical voxels keeps the
// history but still closes the open preview, so a reload forces a new preview.
func (s *session) load(b body, v viewSettings) sample {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil || s.current.digest() != b.digest() {
		s.current = &sample{body: b, view: v, version: 1}
	} else {
		s.current.view = v
		s.current.pending = ""
	}
	return s.current.snapshot()
}

func (s *session) currentSample() (sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return sample{}, errNoSample
	}
	return s.current.snapshot(), nil
}

// setView replaces render settings without touching the body or history.
func (s *session) setView(v viewSettings) (sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return sample{}, errNoSample
	}
	s.current.view = v
	// View settings feed the selection's Z fallback, so a changed view invalidates
	// the open preview just like a body change would.
	s.current.pending = ""
	return s.current.snapshot(), nil
}

// step moves one body between undo and redo. Both directions are body changes:
// they bump the version and close the open preview.
func (s *session) step(back bool) (sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.current
	if cur == nil {
		return sample{}, errNoSample
	}
	if back {
		if len(cur.undo) == 0 {
			return cur.snapshot(), errNoHistory
		}
		last := cur.undo[len(cur.undo)-1]
		cur.undo = cur.undo[:len(cur.undo)-1]
		cur.redo = append(cur.redo, cur.body)
		cur.body = last
	} else {
		if len(cur.redo) == 0 {
			return cur.snapshot(), errNoHistory
		}
		next := cur.redo[len(cur.redo)-1]
		cur.redo = cur.redo[:len(cur.redo)-1]
		cur.undo = append(cur.undo, cur.body)
		cur.body = next
	}
	cur.version++
	cur.pending = ""
	return cur.snapshot(), nil
}

func (s *session) undo() (sample, error) { return s.step(true) }
func (s *session) redo() (sample, error) { return s.step(false) }

// openPreview records the single open preview fingerprint.
func (s *session) openPreview(print string) (sample, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.current == nil {
		return sample{}, errNoSample
	}
	s.current.pending = print
	return s.current.snapshot(), nil
}

// confirm applies the batch only when the fingerprint still matches the open
// preview. Success consumes the preview and pushes history, clearing redo; an
// empty batch, a rejection or a stale fingerprint changes nothing at all.
func (s *session) confirm(print string, mask []bool) (sample, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	cur := s.current
	if cur == nil {
		return sample{}, false, errNoSample
	}
	if cur.pending == "" || cur.pending != print {
		return cur.snapshot(), false, errStalePreview
	}
	if candidateCount(mask) == 0 {
		return cur.snapshot(), false, errNoCandidates
	}
	next, err := planCleanup(cur.volume(), mask)
	if err != nil {
		return cur.snapshot(), false, err
	}
	cur.undo = append(cur.undo, cur.body)
	cur.redo = nil
	cur.body = next
	cur.version++
	cur.pending = ""
	return cur.snapshot(), true, nil
}
