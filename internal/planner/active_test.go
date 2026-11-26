package planner

import (
	"testing"
	"time"

	"github.com/aries1980/lodo/internal/grid"
	"github.com/aries1980/lodo/internal/model"
)

func TestActiveBlocksPreservedAndProtectRemainingSlots(t *testing.T) {
	// Monday 09:15: task A has an in-progress 1h block (09:00..10:00) and 1h
	// total duration, while higher-priority task B (30m) also wants 09:00..12:00.
	// ActiveBlocks must keep A at 09:00..10:00 and push B to 10:00..10:30.
	now := at(9, 9, 15)
	tm := model.TimeMap{
		Slug:    "deep-work",
		Default: true,
		Windows: []model.Window{on(time.Monday, 9, 0, 12, 0)},
	}
	taskA := model.Task{
		ID:       "t-a",
		Text:     "In-progress task",
		Duration: duration(60),
		TimeMaps: []string{"deep-work"},
		Priority: model.PriorityB,
	}
	taskB := model.Task{
		ID:       "t-b",
		Text:     "Urgent task",
		Duration: duration(30),
		TimeMaps: []string{"deep-work"},
		Priority: model.PriorityA,
	}
	activeA := model.Block{
		TaskID: "t-a",
		Index:  0,
		Start:  at(9, 9, 0),
		End:    at(9, 10, 0),
		Slots:  4,
		Kind:   model.BlockFlexible,
	}

	sched, err := Plan(Input{
		Tasks:        []model.Task{taskA, taskB},
		TimeMaps:     []model.TimeMap{tm},
		Busy:         grid.NewMask(7 * 96),
		ActiveBlocks: []model.Block{activeA},
		Now:          now,
		Granularity:  duration(15),
		WindowDays:   7,
		Location:     london,
	})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(sched.Blocks) != 2 {
		t.Fatalf("Blocks = %+v, want 2 blocks", sched.Blocks)
	}
	if sched.Blocks[0].TaskID != "t-a" || !sched.Blocks[0].Start.Equal(at(9, 9, 0)) || !sched.Blocks[0].End.Equal(at(9, 10, 0)) {
		t.Fatalf("active block = %+v, want t-a 09:00..10:00", sched.Blocks[0])
	}
	if sched.Blocks[1].TaskID != "t-b" || !sched.Blocks[1].Start.Equal(at(9, 10, 0)) || !sched.Blocks[1].End.Equal(at(9, 10, 30)) {
		t.Fatalf("task B = %+v, want 10:00..10:30 after active block", sched.Blocks[1])
	}
	if len(sched.Report.Tasks) != 0 {
		t.Fatalf("unexpected shortfalls: %+v", sched.Report.Tasks)
	}
}

func TestActiveBlockCountedEvenWhenTaskDurationShrinks(t *testing.T) {
	// Active block is 1h (09:00..10:00) while edited task duration shrank to
	// 30m: planner keeps the in-progress block intact and places no extra work.
	now := at(9, 9, 15)
	tm := model.TimeMap{
		Slug:    "deep-work",
		Default: true,
		Windows: []model.Window{on(time.Monday, 9, 0, 12, 0)},
	}
	taskA := model.Task{
		ID:       "t-a",
		Text:     "Shrunk task",
		Duration: duration(30),
		TimeMaps: []string{"deep-work"},
	}
	activeA := model.Block{
		TaskID: "t-a",
		Index:  0,
		Start:  at(9, 9, 0),
		End:    at(9, 10, 0),
		Slots:  4,
		Kind:   model.BlockFlexible,
	}
	sched, err := Plan(Input{
		Tasks:        []model.Task{taskA},
		TimeMaps:     []model.TimeMap{tm},
		Busy:         grid.NewMask(7 * 96),
		ActiveBlocks: []model.Block{activeA},
		Now:          now,
		Granularity:  duration(15),
		WindowDays:   7,
		Location:     london,
	})
	if err != nil {
		t.Fatalf("Plan: %v", err)
	}
	if len(sched.Blocks) != 1 || !sched.Blocks[0].Start.Equal(at(9, 9, 0)) || !sched.Blocks[0].End.Equal(at(9, 10, 0)) {
		t.Fatalf("Blocks = %+v, want single preserved active block 09:00..10:00", sched.Blocks)
	}
	if len(sched.Report.Tasks) != 0 {
		t.Fatalf("unexpected shortfalls: %+v", sched.Report.Tasks)
	}
}
