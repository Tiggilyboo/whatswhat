package view

import "testing"

func TestSyncUIExecutorRunsImmediately(t *testing.T) {
	exec := NewSyncUIExecutor()
	ran := false
	exec.Post(func() {
		ran = true
	})

	if !ran {
		t.Fatal("expected callback to run immediately")
	}
}

func TestSyncUIExecutorOrder(t *testing.T) {
	exec := NewSyncUIExecutor()
	out := make([]int, 0, 3)
	exec.Post(func() { out = append(out, 1) })
	exec.Post(func() { out = append(out, 2) })
	exec.Post(func() { out = append(out, 3) })

	if len(out) != 3 || out[0] != 1 || out[1] != 2 || out[2] != 3 {
		t.Fatalf("unexpected execution order: %v", out)
	}
}
