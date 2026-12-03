package main

import (
	"sync"
	"testing"
	"time"

	shuffle "github.com/shuffle/shuffle-shared"
)

func TestScheduleSlot(t *testing.T) {
	schedule := shuffle.ScheduleOld{CreationTime: 1000}
	cases := []struct {
		at   time.Duration // after the creation
		want int64
	}{
		{5 * time.Second, 1},
		{7400 * time.Millisecond, 1}, // clock ahead
		{2600 * time.Millisecond, 1}, // clock behind
		{7600 * time.Millisecond, 2},
		{-time.Second, 0},
		{-3 * time.Second, -1},
	}
	for _, c := range cases {
		at := time.Unix(1000, 0).Add(c.at)
		if got := scheduleSlot(schedule, 5, at); got != c.want {
			t.Errorf("slot at %s = %d, want %d", c.at, got, c.want)
		}
	}
}

// Every backend runs an interval schedule at its creation time plus
// multiples of the interval, wherever it learned of it.
func TestRunAtSlots(t *testing.T) {
	origin := time.Now().Add(-1700 * time.Millisecond).Truncate(time.Second)
	schedule := shuffle.ScheduleOld{CreationTime: origin.Unix()}
	var mu sync.Mutex
	var runs []time.Time
	job := runAtSlots(schedule, 1, func() {
		mu.Lock()
		runs = append(runs, time.Now())
		mu.Unlock()
	})
	time.Sleep(3200 * time.Millisecond)
	job.Quit <- true
	time.Sleep(1200 * time.Millisecond)

	mu.Lock()
	defer mu.Unlock()
	if len(runs) < 3 || len(runs) > 4 {
		t.Fatalf("%d runs in 3.2 seconds, want 3 or 4", len(runs))
	}
	for i, at := range runs {
		if off := at.Sub(origin) % time.Second; off > 200*time.Millisecond {
			t.Errorf("run %d is %s after its slot", i, off)
		}
		if i > 0 && at.Sub(runs[i-1]) < 800*time.Millisecond {
			t.Errorf("runs %d and %d only %s apart", i-1, i, at.Sub(runs[i-1]))
		}
	}
}
