package scheduler

import (
	"context"
	"errors"
	"testing"
	"time"
)

// counter returns a task that counts its runs and fails when fail is set.
func counter(n *int, fail bool) Task {
	return func(context.Context) error {
		*n++
		if fail {
			return errors.New("boom")
		}
		return nil
	}
}

func TestRunDueDaily(t *testing.T) {
	warsaw, err := time.LoadLocation("Europe/Warsaw")
	if err != nil {
		t.Fatal(err)
	}
	s := New(testLogger())
	var runs int
	if err := s.AddDailyTask("daily", "09:30", "Europe/Warsaw", counter(&runs, false)); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	s.runDue(ctx, time.Date(2026, 12, 2, 9, 29, 59, 0, warsaw))
	if runs != 0 {
		t.Fatalf("ran before its minute: %d", runs)
	}

	at := time.Date(2026, 12, 2, 9, 30, 5, 0, warsaw)
	s.runDue(ctx, at)
	if runs != 1 {
		t.Fatalf("runs = %d at 09:30, want 1", runs)
	}
	// The 30 s ticker sees the same minute twice: no second run that day.
	s.runDue(ctx, at.Add(30*time.Second))
	if runs != 1 {
		t.Fatalf("ran twice in the same minute: %d", runs)
	}
	if !s.tasks[0].lastRun.Equal(at) {
		t.Errorf("lastRun = %v, want %v", s.tasks[0].lastRun, at)
	}

	s.runDue(ctx, at.Add(time.Minute))
	if runs != 1 {
		t.Fatalf("ran at 09:31: %d", runs)
	}

	// Next day, same slot: runs again.
	s.runDue(ctx, at.AddDate(0, 0, 1))
	if runs != 2 {
		t.Fatalf("runs = %d next day, want 2", runs)
	}
}

func TestRunDueUsesTaskTimezone(t *testing.T) {
	s := New(testLogger())
	var runs int
	if err := s.AddDailyTask("tokyo", "08:00", "Asia/Tokyo", counter(&runs, false)); err != nil {
		t.Fatal(err)
	}
	// 23:00 UTC = 08:00 next day in Tokyo.
	s.runDue(context.Background(), time.Date(2026, 12, 1, 23, 0, 10, 0, time.UTC))
	if runs != 1 {
		t.Fatalf("runs = %d, want 1 (task time is in its own zone)", runs)
	}
	s.runDue(context.Background(), time.Date(2026, 12, 1, 8, 0, 10, 0, time.UTC))
	if runs != 1 {
		t.Fatalf("ran at 08:00 UTC: %d", runs)
	}
}

func TestRunDueFailedTaskCountsAsRun(t *testing.T) {
	s := New(testLogger())
	var runs int
	if err := s.AddDailyTask("failing", "03:00", "UTC", counter(&runs, true)); err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC)
	s.runDue(context.Background(), at)
	s.runDue(context.Background(), at.Add(30*time.Second))
	if runs != 1 {
		t.Fatalf("failed task retried in the same day: runs = %d", runs)
	}
	if !s.tasks[0].lastRun.Equal(at) {
		t.Errorf("lastRun not set after failure: %v", s.tasks[0].lastRun)
	}
}

func TestRunDueMonthlyOnlyLastDay(t *testing.T) {
	s := New(testLogger())
	var runs int
	if err := s.AddMonthlyTask("monthly", "23:55", "UTC", counter(&runs, false)); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	s.runDue(ctx, time.Date(2026, 11, 29, 23, 55, 0, 0, time.UTC))
	if runs != 0 {
		t.Fatalf("monthly ran before the last day: %d", runs)
	}
	s.runDue(ctx, time.Date(2026, 11, 30, 23, 55, 0, 0, time.UTC))
	if runs != 1 {
		t.Fatalf("monthly runs = %d on Nov 30, want 1", runs)
	}
	s.runDue(ctx, time.Date(2026, 11, 30, 23, 55, 30, 0, time.UTC))
	if runs != 1 {
		t.Fatalf("monthly ran twice: %d", runs)
	}
	// Leap year February.
	s.runDue(ctx, time.Date(2028, 2, 28, 23, 55, 0, 0, time.UTC))
	if runs != 1 {
		t.Fatalf("monthly ran on Feb 28 of a leap year: %d", runs)
	}
	s.runDue(ctx, time.Date(2028, 2, 29, 23, 55, 0, 0, time.UTC))
	if runs != 2 {
		t.Fatalf("monthly runs = %d on Feb 29 2028, want 2", runs)
	}
}

func TestRunDueSeveralTasksIndependent(t *testing.T) {
	s := New(testLogger())
	var a, b int
	if err := s.AddDailyTask("a", "10:00", "UTC", counter(&a, false)); err != nil {
		t.Fatal(err)
	}
	if err := s.AddDailyTask("b", "11:00", "UTC", counter(&b, false)); err != nil {
		t.Fatal(err)
	}
	s.runDue(context.Background(), time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC))
	if a != 1 || b != 0 {
		t.Fatalf("a=%d b=%d at 10:00", a, b)
	}
	s.runDue(context.Background(), time.Date(2026, 12, 2, 11, 0, 0, 0, time.UTC))
	if a != 1 || b != 1 {
		t.Fatalf("a=%d b=%d at 11:00", a, b)
	}
}

func TestCheckTasksUsesNow(t *testing.T) {
	s := New(testLogger())
	var runs int
	now := time.Now().UTC()
	slot := now.Format("15:04")
	if err := s.AddDailyTask("now", slot, "UTC", counter(&runs, false)); err != nil {
		t.Fatal(err)
	}
	s.checkTasks(context.Background())
	// The minute may roll over between Format and checkTasks; accept that.
	if runs != 1 && time.Now().UTC().Format("15:04") == slot {
		t.Fatalf("checkTasks did not run the task due now: %d", runs)
	}
}
