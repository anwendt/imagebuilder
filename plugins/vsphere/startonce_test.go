package vsphere

import (
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestStartOnceConcurrentCallsStartOneBuild(t *testing.T) {
	forgetStart("b-conc")
	var starts int32
	var wg sync.WaitGroup
	refs := make([]string, 4)
	for i := range refs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s, err := startOnce("b-conc", func() (*vsphereRemoteBuildState, error) {
				atomic.AddInt32(&starts, 1)
				time.Sleep(50 * time.Millisecond)
				return &vsphereRemoteBuildState{OperationRef: "vsphere://remote-build/b-conc?vmRef=vm-1"}, nil
			})
			if err != nil {
				t.Error(err)
				return
			}
			refs[i] = s.OperationRef
		}(i)
	}
	wg.Wait()
	if starts != 1 {
		t.Fatalf("started %d times, want 1", starts)
	}
	for _, r := range refs {
		if r != "vsphere://remote-build/b-conc?vmRef=vm-1" {
			t.Fatalf("every call must get the first state, got %q", r)
		}
	}
	forgetStart("b-conc")
	if _, err := startOnce("b-conc", func() (*vsphereRemoteBuildState, error) {
		atomic.AddInt32(&starts, 1)
		return &vsphereRemoteBuildState{}, nil
	}); err != nil || starts != 2 {
		t.Fatalf("after cleanup a new start is allowed: %d %v", starts, err)
	}
	forgetStart("b-conc")
}

func TestStartOnceRetriesAfterFailure(t *testing.T) {
	forgetStart("b-fail")
	calls := 0
	_, err := startOnce("b-fail", func() (*vsphereRemoteBuildState, error) { calls++; return nil, errors.New("boom") })
	if err == nil {
		t.Fatal("want error")
	}
	if _, err := startOnce("b-fail", func() (*vsphereRemoteBuildState, error) { calls++; return &vsphereRemoteBuildState{}, nil }); err != nil || calls != 2 {
		t.Fatalf("failed start must be retried: calls=%d err=%v", calls, err)
	}
	forgetStart("b-fail")
}
