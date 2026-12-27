package ttlmap_test

import (
	"sync"
	"testing"
	"time"

	"github.com/penndev/gopkg/ttlmap"
)

func TestNew(t *testing.T) {
	tm := ttlmap.New()
	for _, ttl := range []time.Duration{time.Minute, 0, -time.Second} {
		tm.Set("penn", "penndev", ttl)
		if got, ok := tm.Get("penn"); !ok || got != "penndev" {
			t.Fatalf("Get after Set with ttl %v = (%v, %v)", ttl, got, ok)
		}
	}
	if _, ok := tm.Get("missing"); ok {
		t.Fatal("unexpected hit for missing key")
	}
}

// Load bypasses Get's lazy expiration, so only background cleanup can pass this check.
func waitForCleanup(t *testing.T, tm *ttlmap.Map, key string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		if _, ok := tm.Load(key); !ok {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%q was not removed by background cleanup", key)
		}
		time.Sleep(time.Millisecond)
	}
}

func TestRefreshSurvivesOldDeadline(t *testing.T) {
	tm := ttlmap.New()
	tm.Set("key", "old", 10*time.Millisecond)
	tm.Set("key", []int{42}, time.Minute)
	// Once the later marker is gone, the old deadline has also been processed.
	tm.Set("marker", true, 25*time.Millisecond)
	waitForCleanup(t, tm, "marker")
	got, ok := tm.Get("key")
	values, isSlice := got.([]int)
	if !ok || !isSlice || len(values) != 1 || values[0] != 42 {
		t.Fatalf("refreshed key = (%v, %v)", got, ok)
	}
}

func TestEarlierDeadline(t *testing.T) {
	tm := ttlmap.New()
	tm.Set("a", 1, time.Minute)
	tm.Set("b", 2, 10*time.Millisecond)
	waitForCleanup(t, tm, "b")
	if got, ok := tm.Get("a"); !ok || got != 1 {
		t.Fatalf("later key = (%v, %v)", got, ok)
	}
}

func TestCleanupRestartsAfterEmpty(t *testing.T) {
	tm := ttlmap.New()
	for _, key := range []string{"a", "b"} {
		tm.Set(key, 1, 10*time.Millisecond)
		waitForCleanup(t, tm, key)
	}
}

func TestConcurrentRefresh(t *testing.T) {
	tm := ttlmap.New()
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				tm.Set("key", j, time.Microsecond)
				tm.Get("key")
			}
		}()
	}
	wg.Wait()
	tm.Set("key", "last", time.Minute)
	tm.Set("marker", true, 10*time.Millisecond)
	waitForCleanup(t, tm, "marker")
	if got, ok := tm.Get("key"); !ok || got != "last" {
		t.Fatalf("last write = (%v, %v)", got, ok)
	}
}
