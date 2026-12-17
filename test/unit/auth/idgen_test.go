package auth_test

import (
	"sync"
	"testing"

	"fim/pkg/idgen"
)

func TestGeneratorProducesUniqueIncreasingIDs(t *testing.T) {
	gen, err := idgen.NewGenerator(7)
	if err != nil {
		t.Fatalf("new generator: %v", err)
	}
	const workers, perWorker = 8, 200
	results := make(chan int64, workers*perWorker)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < perWorker; j++ {
				results <- gen.NextID()
			}
		}()
	}
	wg.Wait()
	close(results)
	seen := make(map[int64]bool, workers*perWorker)
	for id := range results {
		if id <= 0 {
			t.Fatalf("non-positive id %d", id)
		}
		if seen[id] {
			t.Fatalf("duplicate id %d", id)
		}
		seen[id] = true
	}
	prev := gen.NextID()
	for i := 0; i < 100; i++ {
		next := gen.NextID()
		if next <= prev {
			t.Fatalf("id not increasing: prev=%d next=%d", prev, next)
		}
		prev = next
	}
}

func TestGeneratorRejectsInvalidNodeID(t *testing.T) {
	if _, err := idgen.NewGenerator(-1); err == nil {
		t.Fatal("negative node id should fail")
	}
	if _, err := idgen.NewGenerator(1024); err == nil {
		t.Fatal("node id above 1023 should fail")
	}
	if _, err := idgen.NewGenerator(1023); err != nil {
		t.Fatalf("max node id should be accepted: %v", err)
	}
}

func TestGeneratorIDsRemainJavaScriptSafe(t *testing.T) {
	gen, err := idgen.NewGenerator(1023)
	if err != nil {
		t.Fatalf("new generator: %v", err)
	}
	const maxSafeInteger int64 = 1<<53 - 1
	for i := 0; i < 20; i++ {
		id := gen.NextID()
		if id <= 0 || id > maxSafeInteger {
			t.Fatalf("id %d outside JavaScript safe integer range [1,%d]", id, maxSafeInteger)
		}
	}
}

func TestDefaultGenerator(t *testing.T) {
	if err := idgen.InitDefault(3); err != nil {
		t.Fatalf("init default: %v", err)
	}
	a, b := idgen.NextID(), idgen.NextID()
	if a <= 0 || b <= a {
		t.Fatalf("default generator ids a=%d b=%d", a, b)
	}
	if err := idgen.InitDefault(9999); err == nil {
		t.Fatal("invalid node id should fail")
	}
}
