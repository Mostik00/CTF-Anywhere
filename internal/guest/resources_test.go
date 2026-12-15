package guest

import "testing"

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
