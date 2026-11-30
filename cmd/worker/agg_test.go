package main

import (
	"testing"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/metrics"
)

// Mọi job tổng hợp đã khai (do hệ chủ dữ liệu khai, #328) hợp lệ với k sàn tạm, id không trùng.
func TestDeclaredAggJobs_W64(t *testing.T) {
	if len(aggJobs) == 0 {
		t.Fatal("không có job tổng hợp nào đã khai")
	}
	seen := map[string]bool{}
	for _, j := range aggJobs {
		if err := metrics.ValidateAggJob(j); err != nil {
			t.Errorf("%s: %v", j.ID, err)
		}
		if seen[j.ID] {
			t.Errorf("trùng job %s", j.ID)
		}
		seen[j.ID] = true
	}
}
