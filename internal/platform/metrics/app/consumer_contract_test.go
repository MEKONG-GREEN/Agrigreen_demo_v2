package app

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/MEKONG-GREEN/Agrigreen_demo_v2/contracts/events"
	coopport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/cooperative/port"
	mechport "github.com/MEKONG-GREEN/Agrigreen_demo_v2/internal/platform/mechanization/port"
)

// fillAll gán giá trị khác rỗng cho mọi trường (con trỏ được cấp phát, chuỗi là một UUID hợp lệ để trường
// format uuid của kiểu sinh giải được).
func fillAll(v reflect.Value) {
	switch v.Kind() {
	case reflect.Pointer:
		v.Set(reflect.New(v.Type().Elem()))
		fillAll(v.Elem())
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				fillAll(v.Field(i))
			}
		}
	case reflect.Array:
		for i := range v.Len() {
			v.Index(i).SetUint(uint64(i + 1))
		}
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillAll(v.Index(0))
	case reflect.Map:
		v.Set(reflect.MakeMap(v.Type()))
		e := reflect.New(v.Type().Elem()).Elem()
		fillAll(e)
		v.SetMapIndex(reflect.ValueOf("k"), e)
	case reflect.String:
		v.SetString("0193a5c0-0000-7000-8000-000000000001")
	case reflect.Int, reflect.Int64:
		v.SetInt(7)
	case reflect.Bool:
		v.SetBool(true)
	}
}

// TestLayerEventContracts (#326): payload bên phát (port của HTX, CGH) giải bằng kiểu sinh từ contracts/events
// không mất trường nào — consumer pf.metrics.layer_log không cần import port của hệ phát.
func TestLayerEventContracts(t *testing.T) {
	cases := []struct {
		typ      string
		producer any
		consumer any
	}{
		{events.EventGeoPlotCreated, &coopport.PlotCreatedV1{}, &events.GeoPlotCreatedV1{}},
		{events.EventGeoPlotBoundaryRecorded, &coopport.PlotBoundaryRecordedV1{}, &events.GeoPlotBoundaryRecordedV1{}},
		{events.EventGeoPlotRetired, &coopport.PlotRetiredV1{}, &events.GeoPlotRetiredV1{}},
		{events.EventGeoPlotRestored, &coopport.PlotRestoredV1{}, &events.GeoPlotRestoredV1{}},
		{events.EventGeoCooperativeBoundaryRecorded, &coopport.CooperativeBoundaryRecordedV1{}, &events.GeoCooperativeBoundaryRecordedV1{}},
		{events.EventCropcycleSeasonOpened, &coopport.SeasonOpenedV1{}, &events.CropcycleSeasonOpenedV1{}},
		{events.EventCropcycleSeasonCompleted, &coopport.SeasonCompletedV1{}, &events.CropcycleSeasonCompletedV1{}},
		{events.EventCropcycleSeasonCorrected, &coopport.SeasonCorrectedV1{}, &events.CropcycleSeasonCorrectedV1{}},
		{events.EventMechanizationBalanceComputed, &mechport.BalanceComputedV1{}, &events.MechanizationBalanceComputedV1{}},
	}
	names := map[string]string{
		events.EventGeoPlotCreated: coopport.EventPlotCreated, events.EventGeoPlotBoundaryRecorded: coopport.EventPlotBoundaryRecorded,
		events.EventGeoPlotRetired: coopport.EventPlotRetired, events.EventGeoPlotRestored: coopport.EventPlotRestored,
		events.EventGeoCooperativeBoundaryRecorded: coopport.EventCooperativeBoundaryRecorded,
		events.EventCropcycleSeasonOpened:          coopport.EventSeasonOpened, events.EventCropcycleSeasonCompleted: coopport.EventSeasonCompleted,
		events.EventCropcycleSeasonCorrected:     coopport.EventSeasonCorrected,
		events.EventMechanizationBalanceComputed: mechport.EventBalanceComputed,
	}
	for _, c := range cases {
		if names[c.typ] != c.typ {
			t.Errorf("tên sự kiện sinh %q khác hằng của bên phát %q", c.typ, names[c.typ])
		}
		fillAll(reflect.ValueOf(c.producer).Elem())
		raw, err := json.Marshal(c.producer)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(raw, c.consumer); err != nil {
			t.Fatalf("%s: kiểu sinh không giải được payload bên phát: %v", c.typ, err)
		}
		back, err := json.Marshal(c.consumer)
		if err != nil {
			t.Fatal(err)
		}
		var want, got map[string]any
		_ = json.Unmarshal(raw, &want)
		_ = json.Unmarshal(back, &got)
		if !reflect.DeepEqual(want, got) {
			t.Errorf("%s: mất/lệch trường\nbên phát %s\nkiểu sinh %s", c.typ, raw, back)
		}
	}
	if len(cases) != len(LayerEvents)-2 { // trừ pf.geo.facility.recorded, pf.waterway.network.published (port lõi)
		t.Errorf("LayerEvents có %d sự kiện, test phủ %d sự kiện hệ HTX/CGH", len(LayerEvents), len(cases))
	}
}
