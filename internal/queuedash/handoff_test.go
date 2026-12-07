package queuedash

import (
	"strings"
	"testing"

	"github.com/milehighideas/claude-hooks/internal/commitqueue"
)

func TestParseLogRecordsAHandoff(t *testing.T) {
	log := ParseLog(strings.Join([]string{
		"[run-commit] queued at 1796000000 pid 42 on main in /code/app",
		"[commit-slot] x holds slot-2 from 10:00:00",
		"  ▶ 10:00:01 Changelog",
		"[commit-slot] x handed slot-2 back; its checks run on M1",
		"",
	}, "\n"))
	if log.Slot == nil || log.Slot.Number != 2 || log.Slot.HandedTo != "M1" {
		t.Fatalf("Slot = %+v, want slot 2 handed to M1", log.Slot)
	}
	if handed := handedTo(log.Slot); handed == nil || *handed != "M1" {
		t.Errorf("handedTo = %v, want M1", handed)
	}
}

func TestHandoffLineBeforeASlotIsIgnored(t *testing.T) {
	log := ParseLog("[commit-slot] x handed slot-2 back; its checks run on M1\n")
	if log.Slot != nil {
		t.Errorf("Slot = %+v, want none", log.Slot)
	}
	if handedTo(nil) != nil {
		t.Error("handedTo(nil) is not nil")
	}
}

func TestQueueSlotsCarryTheWorker(t *testing.T) {
	slots := queueSlots(commitqueue.Snapshot{Held: []commitqueue.Slot{
		{Number: 1, Name: "local", Repo: "/r/.git"},
		{Number: 0, Name: "remote", Repo: "/r/.git", Worker: "Tower", LocalSlot: 2},
	}})
	if slots[0].Worker != "" || slots[1].Worker != "Tower" || slots[1].Slot != 0 {
		t.Errorf("queueSlots = %+v", slots)
	}
}
