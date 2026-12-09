package memo

import "testing"

func TestGetWorksOutEachKeyOnceUntilTheCacheIsFull(t *testing.T) {
	calls := 0
	double := func(n int) int { calls++; return 2 * n }
	cache := New[int, int](2)
	for _, n := range []int{1, 1, 2, 2} {
		if got := cache.Get(n, double); got != 2*n {
			t.Fatalf("Get(%d) = %d", n, got)
		}
	}
	if calls != 2 {
		t.Fatalf("worked out %d times, not 2", calls)
	}
	cache.Get(3, double)
	cache.Get(1, double)
	if calls != 4 {
		t.Fatalf("a full cache kept its results: worked out %d times, not 4", calls)
	}
}
