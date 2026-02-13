package view

import "testing"

func TestTrimPendingMessageRowRemovesOnlyPending(t *testing.T) {
	rowA := &messageRowUi{}
	pending := &messageRowUi{}

	rows, err := trimPendingMessageRow([]*messageRowUi{rowA, pending}, pending)
	if err != nil {
		t.Fatalf("trimPendingMessageRow returned error: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("expected one row after trimming pending, got %d", len(rows))
	}
	if rows[0] != rowA {
		t.Fatalf("expected remaining row to be original first row")
	}
}

func TestTrimPendingMessageRowFailsWhenPendingNotLast(t *testing.T) {
	pending := &messageRowUi{}
	other := &messageRowUi{}

	_, err := trimPendingMessageRow([]*messageRowUi{pending, other}, pending)
	if err == nil {
		t.Fatalf("expected error when pending row is not last")
	}
}
