package transport

import (
	"sync"
	"testing"
	"time"
)

func TestRateLimiter_Allow(t *testing.T) {
	// 10 requests per second, burst of 5
	rl := newRateLimiter(10, 5)

	// First 5 requests should be allowed (burst)
	for i := 0; i < 5; i++ {
		if !rl.Allow() {
			t.Errorf("Request %d should be allowed", i)
		}
	}
}

func TestRateLimiter_Exceed(t *testing.T) {
	// 10 requests per second, burst of 3
	rl := newRateLimiter(10, 3)

	// Consume all burst tokens
	for i := 0; i < 3; i++ {
		rl.Allow()
	}

	// Next request should be denied
	if rl.Allow() {
		t.Error("Request should be denied after burst exhausted")
	}
}

func TestRateLimiter_Recovery(t *testing.T) {
	// 100 requests per second, burst of 2
	rl := newRateLimiter(100, 2)

	// Consume all burst tokens
	rl.Allow()
	rl.Allow()

	// Should be denied now
	if rl.Allow() {
		t.Error("Should be denied immediately after burst exhausted")
	}

	// Wait for tokens to recover (10ms should give us 1 token at 100/s)
	time.Sleep(15 * time.Millisecond)

	// Should be allowed after recovery
	if !rl.Allow() {
		t.Error("Should be allowed after token recovery")
	}
}

func TestRateLimiter_MaxBurst(t *testing.T) {
	// 1000 requests per second, burst of 5
	rl := newRateLimiter(1000, 5)

	// Consume all tokens
	for i := 0; i < 5; i++ {
		rl.Allow()
	}

	// Wait long enough to potentially over-recover
	time.Sleep(50 * time.Millisecond)

	// Count how many we can consume
	count := 0
	for rl.Allow() {
		count++
		if count > 10 {
			break // Safety limit
		}
	}

	// Should not exceed burst size
	if count > 5 {
		t.Errorf("Recovered %d tokens, should not exceed burst of 5", count)
	}
}

func TestRateLimiter_Concurrent(t *testing.T) {
	// Test thread safety
	rl := newRateLimiter(100, 50)

	var wg sync.WaitGroup
	allowed := make(chan bool, 200)

	// Launch 100 goroutines
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			allowed <- rl.Allow()
		}()
	}

	wg.Wait()
	close(allowed)

	// Count allowed requests
	count := 0
	for result := range allowed {
		if result {
			count++
		}
	}

	// Should have allowed exactly burst size
	if count != 50 {
		t.Errorf("Allowed %d requests, expected 50 (burst size)", count)
	}
}

func TestRateLimiter_ZeroRate(t *testing.T) {
	// Edge case: zero rate means no recovery
	rl := newRateLimiter(0, 5)

	// Consume all burst tokens
	for i := 0; i < 5; i++ {
		if !rl.Allow() {
			t.Errorf("Request %d should be allowed from burst", i)
		}
	}

	// Wait and try again - should still be denied (no recovery)
	time.Sleep(10 * time.Millisecond)
	if rl.Allow() {
		t.Error("Should be denied with zero rate (no recovery)")
	}
}

func TestRateLimiter_HighRate(t *testing.T) {
	// High rate: 10000 requests per second
	rl := newRateLimiter(10000, 10)

	// Consume all burst
	for i := 0; i < 10; i++ {
		rl.Allow()
	}

	// Wait 1ms, should recover ~10 tokens
	time.Sleep(time.Millisecond)

	// Should allow at least 1 request
	if !rl.Allow() {
		t.Error("Should allow request after 1ms at high rate")
	}
}

func TestRateLimiter_ConsecutiveDenials(t *testing.T) {
	rl := newRateLimiter(10, 2)

	// Exhaust burst
	rl.Allow()
	rl.Allow()

	// Multiple consecutive denials
	for i := 0; i < 5; i++ {
		if rl.Allow() {
			t.Errorf("Request %d should be denied", i)
		}
	}
}

func TestRateLimiter_InitialState(t *testing.T) {
	rl := newRateLimiter(100, 20)

	// Initial tokens should equal burst size
	if rl.tokens != 20 {
		t.Errorf("Initial tokens = %d, want 20", rl.tokens)
	}
	if rl.maxBurst != 20 {
		t.Errorf("maxBurst = %d, want 20", rl.maxBurst)
	}
	if rl.rate != 100 {
		t.Errorf("rate = %d, want 100", rl.rate)
	}
}

func BenchmarkRateLimiter_Allow(b *testing.B) {
	rl := newRateLimiter(1000000, 1000000) // Very high limit

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rl.Allow()
	}
}

func BenchmarkRateLimiter_Concurrent(b *testing.B) {
	rl := newRateLimiter(1000000, 1000000)

	b.ResetTimer()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			rl.Allow()
		}
	})
}
