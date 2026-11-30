package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/contracts/events"
	coopport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/port"
)

// TestCoopSeasonAreaContract (#326, D-03, D-24): payload pf.cropcycle.coop_season_area.changed của HTX giải bằng
// kiểu sinh từ contracts/events không mất trường — CGH không cần import port HTX.
func TestCoopSeasonAreaContract(t *testing.T) {
	if events.EventCropcycleCoopSeasonAreaChanged != coopport.EventCoopSeasonAreaChanged {
		t.Fatalf("tên sự kiện sinh %q khác bên phát %q", events.EventCropcycleCoopSeasonAreaChanged, coopport.EventCoopSeasonAreaChanged)
	}
	in := coopport.CoopSeasonAreaChangedV1{CooperativeRef: uuid.New(), SeasonCode: "DX", SeasonYear: 2026, AreaHa: "12.5000",
		Seasons: 3, OpenSeasons: 2, CompletedSeasons: 1, SourceAt: "2026-11-30T01:02:03Z"}
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out events.CropcycleCoopSeasonAreaChangedV1
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	back, _ := json.Marshal(out)
	var want, got map[string]any
	_ = json.Unmarshal(raw, &want)
	_ = json.Unmarshal(back, &got)
	if !reflect.DeepEqual(want, got) {
		t.Fatalf("mất/lệch trường\nbên phát %s\nkiểu sinh %s", raw, back)
	}
}
