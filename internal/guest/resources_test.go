package guest

import "testing"

func TestHostLimit(t *testing.T) {
	for _, tc := range []struct {
		practice  bool
		ram, cpus int
		want      Resources
	}{
		{true, 0, 2, Resources{1, 0}},
		{true, 3071, 1, Resources{0, 128}},
		{true, 3072, 2, Resources{1, 256}},
		{true, 3327, 3, Resources{1, 256}},
		{true, 3328, 4, Resources{2, 384}},
		{true, 4096, 4, Resources{2, 768}},
		{true, 6656, 8, Resources{2, 2048}},
		{false, 3840, 2, Resources{2, 384}},
		{false, 4096, 2, Resources{2, 512}},
		{false, 7168, 4, Resources{2, 2048}},
		{true, 32768, 16, Resources{2, 2048}},
	} {
		if got := hostLimit(tc.practice, tc.ram, tc.cpus); got != tc.want {
			t.Errorf("hostLimit(%v, %d, %d) = %v, want %v", tc.practice, tc.ram, tc.cpus, got, tc.want)
		}
	}
}

func TestFits(t *testing.T) {
	limit := Resources{CPU: 2, RAM: 2048}
	for _, r := range []Resources{{1, 256}, {1, 384}, {2, 512}, {2, 2048}} {
		if !r.Fits(limit) {
			t.Errorf("rejected %+v", r)
		}
	}
	for _, r := range []Resources{{0, 384}, {-1, 512}, {3, 512}, {1, 0}, {1, 128}, {1, 385}, {1, 2176}} {
		if r.Fits(limit) {
			t.Errorf("accepted %+v", r)
		}
	}
	if (Resources{2, 512}).Fits(Resources{1, 512}) || (Resources{1, 512}).Fits(Resources{1, 384}) {
		t.Fatal("ignored host limits")
	}
}
