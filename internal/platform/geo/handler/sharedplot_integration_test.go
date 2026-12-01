package handler_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/geo"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/geo/port"
	partyport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/party/port"
	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/shared/ids"
)

// claimedAnchors thay partyport.HTXAnchors: mọi neo đã nhận quyền, gắn Nút org.
type claimedAnchors struct{ org uuid.UUID }

func (a claimedAnchors) AnchorState(_ context.Context, id uuid.UUID) (partyport.HTXAnchorState, bool, error) {
	return partyport.HTXAnchorState{AnchorID: id, OrgRef: a.org, Status: "claimed"}, true, nil
}

// post gọi API không qua t (chạy trong goroutine).
func (c caller) post(path string, body any) (int, map[string]any, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequest(http.MethodPost, c.f.app.URL+path, bytes.NewReader(b))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Idempotency-Key", key())
	req.Header.Set("Content-Type", "application/json")
	r, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = r.Body.Close() }()
	raw, err := io.ReadAll(r.Body)
	if err != nil {
		return 0, nil, err
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return r.StatusCode, nil, fmt.Errorf("%w: %s", err, raw)
	}
	return r.StatusCode, m, nil
}

// #336 (#319): hai lô nhập thửa dùng chung đồng thời, cùng tập mã thửa nguồn nhưng thứ tự ngược nhau, không khoá chéo
// nhau ở khoá duy nhất (tenant, nguồn, mã) — không lô nào lỗi 40P01; mỗi mã đúng một thửa, lô còn lại thấy "đã có".
func TestSharedPlotImportConcurrentReverseOrder_NDC336(t *testing.T) {
	org := ids.New()
	f := newFixture(t, func(d *geo.Deps) { d.Anchors = claimedAnchors{org: org} })
	kn := f.as(f.tenant, org, port.RoleExtensionPlotImport)
	anchor := ids.New().String()
	const n, rounds = 40, 8
	for round := range rounds {
		plots := make([]any, n)
		for i := range n {
			lon, lat := 105.70+float64(i)*0.002, 10.00+float64(round)*0.002
			plots[i] = map[string]any{"source_ref": fmt.Sprintf("R%d-%03d", round, i), "area_ha": "1.2000",
				"geometry": map[string]any{"type": "Polygon", "coordinates": [][][]float64{{{lon, lat}, {lon + 0.001, lat},
					{lon + 0.001, lat + 0.001}, {lon, lat + 0.001}, {lon, lat}}}}}
		}
		rev := slices.Clone(plots)
		slices.Reverse(rev)
		type out struct {
			status int
			body   map[string]any
			err    error
		}
		res := make([]out, 2)
		var wg sync.WaitGroup
		for k, batch := range [][]any{plots, rev} {
			wg.Go(func() {
				st, body, err := kn.post("/v1/connector/geo/plot-imports", map[string]any{"anchor_id": anchor, "plots": batch})
				res[k] = out{st, body, err}
			})
		}
		wg.Wait()
		accepted := 0
		for k, r := range res {
			if r.err != nil || r.status != http.StatusOK {
				t.Fatalf("vòng %d lô %d: HTTP %d %v %v", round, k, r.status, r.body, r.err)
			}
			a, _ := get(r.body, "accepted", "count").(float64)
			p, _ := get(r.body, "replayed", "count").(float64)
			if int(a+p) != n {
				t.Fatalf("vòng %d lô %d: nhập mới %v + đã có %v ≠ %d", round, k, a, p, n)
			}
			accepted += int(a)
		}
		if accepted != n {
			t.Fatalf("vòng %d: tổng nhập mới %d, mong %d (mỗi mã một thửa)", round, accepted, n)
		}
	}
}
