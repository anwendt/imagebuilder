package vsphere

import (
	"sync"
	"time"

	"github.com/anwendt/imagebuilder/pkg/plugin/platform"
)

// ADR-015: the operator can call ReconcileRemoteBuild for the same build twice
// before it stored the operation ref of the first call (stale informer cache
// after a long import). The second call used to find the half-registered build
// VM as a leftover, destroy it and import again, and the operator then kept the
// ref of the destroyed VM. Starting a build is therefore idempotent per build
// ID: concurrent calls wait for the first one, and a repeated call receives the
// state the first one produced instead of importing again.

const startStateTTL = 2 * time.Hour

type startEntry struct {
	mu    sync.Mutex
	state *vsphereRemoteBuildState
	at    time.Time
}

var (
	startMu      sync.Mutex
	startEntries = map[string]*startEntry{}
)

func startEntryFor(buildID string) *startEntry {
	startMu.Lock()
	defer startMu.Unlock()
	now := time.Now()
	for id, e := range startEntries {
		if id != buildID && e.mu.TryLock() {
			if !e.at.IsZero() && now.Sub(e.at) > startStateTTL {
				delete(startEntries, id)
			}
			e.mu.Unlock()
		}
	}
	e := startEntries[buildID]
	if e == nil {
		e = &startEntry{}
		startEntries[buildID] = e
	}
	return e
}

// startOnce runs start at most once successfully per build ID within this
// provider process. A failed start is not remembered and may be retried.
func startOnce(buildID string, start func() (*vsphereRemoteBuildState, error)) (*vsphereRemoteBuildState, error) {
	if buildID == "" {
		return start()
	}
	e := startEntryFor(buildID)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state != nil {
		cp := *e.state
		return &cp, nil
	}
	state, err := start()
	if err != nil {
		return nil, err
	}
	if state.Phase == platform.RemoteBuildPhasePending {
		// Queued: nothing was started yet, the next call tries again.
		return state, nil
	}
	cp := *state
	e.state = &cp
	e.at = time.Now()
	return state, nil
}

func forgetStart(buildID string) {
	startMu.Lock()
	delete(startEntries, buildID)
	startMu.Unlock()
}
