package poststep

import "testing"

func TestTheChildRunsNicedAsNice1DoesIt(t *testing.T) {
	for _, tt := range []struct{ current, want int }{{0, 10}, {5, 15}, {12, 19}, {19, 19}, {-5, 5}} {
		var set int
		oldGet, oldSet := priorityOfSelf, setPriorityOfSelf
		priorityOfSelf = func() (int, error) { return tt.current, nil }
		setPriorityOfSelf = func(p int) error { set = p; return nil }
		niceSelf()
		priorityOfSelf, setPriorityOfSelf = oldGet, oldSet
		if set != tt.want {
			t.Errorf("from %d: set %d, want %d", tt.current, set, tt.want)
		}
	}
}
