package store

// Lớp hình học dùng chung của lõi (pf 20261130055230, #319): thửa các hệ đẩy xuống và biên bản đối soát mỗi lời gọi.

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// SharedPlot là một thửa của lớp hình học dùng chung.
type SharedPlot struct {
	TenantID       uuid.UUID
	ID             uuid.UUID
	Source         string // kn | htx
	SourceRef      string
	AnchorID       uuid.UUID
	OrgRef         uuid.UUID
	GeoJSON        string // MultiPolygon do domain dựng (ghi) / hình đã lưu (đọc)
	PointCount     int
	DeclaredAreaHa decimal.Decimal
	AreaHa         decimal.Decimal // trắc địa, tính trong DB
	CommuneCode    *string
	ImportID       uuid.UUID
	ActorRef       uuid.UUID
	ImportedAt     time.Time
}

// InsertSharedPlot ghi thửa mới; diện tích trắc địa và xã (ranh giới xã hiện hành chứa điểm trong thửa) tính trong DB.
// Mã nguồn đã có → (false, nil), không ghi gì (bên gọi so với dòng đã có bằng SharedPlotMatch).
func InsertSharedPlot(ctx context.Context, tx pgx.Tx, p SharedPlot) (bool, error) {
	tag, err := tx.Exec(ctx, `WITH n AS (SELECT `+geomSQL("$7")+` AS g)
	  INSERT INTO pf_geo.shared_plot (tenant_id, id, source, source_ref, anchor_id, org_ref, geom, point_count, declared_area_ha,
	    area_ha, commune_code, import_id, actor_ref, imported_at)
	  SELECT $1::uuid, $2::uuid, $3::text, $4::text, $5::uuid, $6::uuid, n.g, $8::int, $9::numeric,
	    (ST_Area(n.g::geography) / 10000)::numeric(14,4),
	    (SELECT b.unit_code FROM pf_geo.admin_boundary b
	      WHERE b.level = 'commune' AND b.superseded_at IS NULL AND ST_Covers(b.geom, ST_PointOnSurface(n.g))
	      ORDER BY b.unit_code LIMIT 1),
	    $10::uuid, $11::uuid, $12::timestamptz
	  FROM n
	  ON CONFLICT (tenant_id, source, source_ref) DO NOTHING`,
		p.TenantID, p.ID, p.Source, p.SourceRef, p.AnchorID, p.OrgRef, p.GeoJSON, p.PointCount, p.DeclaredAreaHa.String(),
		p.ImportID, p.ActorRef, p.ImportedAt.UTC())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// SharedPlotMatch so thửa đã có theo mã nguồn với hình mới: trả id, có cùng neo và cùng hình (ST_Equals) hay không,
// và diện tích trắc địa đã lưu.
func SharedPlotMatch(ctx context.Context, tx pgx.Tx, source, ref string, anchorID uuid.UUID, geojson string) (uuid.UUID, bool, decimal.Decimal, error) {
	var id uuid.UUID
	var same bool
	var area string
	err := tx.QueryRow(ctx, `SELECT p.id, p.anchor_id = $3::uuid AND ST_Equals(p.geom, `+geomSQL("$4")+`), p.area_ha::text
	  FROM pf_geo.shared_plot p WHERE p.source = $1::text AND p.source_ref = $2::text`, source, ref, anchorID, geojson).
		Scan(&id, &same, &area)
	if err != nil {
		return uuid.Nil, false, decimal.Zero, err
	}
	d, err := decOf(area)
	return id, same, d, err
}

// SharedPlotImport là một dòng biên bản đối soát / vết kiểm toán lời gọi nhập.
type SharedPlotImport struct {
	TenantID           uuid.UUID
	ID                 uuid.UUID
	Source             string
	AnchorID           *uuid.UUID
	Outcome            string // completed | mã problem
	Received           int
	Accepted           int
	Replayed           int
	Rejected           int
	ReceivedAreaHa     decimal.Decimal
	AcceptedAreaHa     decimal.Decimal
	ReplayedAreaHa     decimal.Decimal
	RejectedAreaHa     decimal.Decimal
	AcceptedGeomAreaHa decimal.Decimal
	Rejections         json.RawMessage // mảng JSON
	ActorRef           uuid.UUID
	IdemKey            *string
	CalledAt           time.Time
}

// InsertSharedPlotImport ghi một dòng biên bản.
func InsertSharedPlotImport(ctx context.Context, tx pgx.Tx, r SharedPlotImport) error {
	rej := r.Rejections
	if len(rej) == 0 {
		rej = json.RawMessage("[]")
	}
	_, err := tx.Exec(ctx, `INSERT INTO pf_geo.shared_plot_import (tenant_id, id, source, anchor_id, outcome, received, accepted,
	    replayed, rejected, received_area_ha, accepted_area_ha, replayed_area_ha, rejected_area_ha, accepted_geom_area_ha, rejections,
	    actor_ref, idem_key, called_at)
	  VALUES ($1::uuid, $2::uuid, $3::text, $4::uuid, $5::text, $6::int, $7::int, $8::int, $9::int, $10::numeric, $11::numeric,
	    $12::numeric, $13::numeric, $14::numeric, $15::jsonb, $16::uuid, $17::text, $18::timestamptz)`,
		r.TenantID, r.ID, r.Source, r.AnchorID, r.Outcome, r.Received, r.Accepted, r.Replayed, r.Rejected,
		r.ReceivedAreaHa.String(), r.AcceptedAreaHa.String(), r.ReplayedAreaHa.String(), r.RejectedAreaHa.String(),
		r.AcceptedGeomAreaHa.String(), string(rej), r.ActorRef, r.IdemKey, r.CalledAt.UTC())
	return err
}

// SharedPlotQuery là truy vấn lớp thửa dùng chung theo khung nhìn và phạm vi.
type SharedPlotQuery struct {
	BBox
	Filter
	Limit int
}

// ListSharedPlotsBBox trả thửa giao khung nhìn trong phạm vi: toàn quốc thấy hết; phạm vi xã theo commune_code (thửa chưa
// xác định xã chỉ toàn quốc thấy); quản lý HTX chỉ thửa của Nút mình.
func ListSharedPlotsBBox(ctx context.Context, tx pgx.Tx, q SharedPlotQuery) ([]SharedPlot, error) {
	rows, err := tx.Query(ctx, `SELECT p.id, p.source, p.anchor_id, p.org_ref, ST_AsGeoJSON(p.geom, 7), p.area_ha::text, p.commune_code
	  FROM pf_geo.shared_plot p
	  WHERE p.geom && ST_MakeEnvelope($1::float8, $2::float8, $3::float8, $4::float8, 4326)
	    AND ($5::boolean OR p.commune_code = ANY($6::text[]))
	    AND (NOT $7::boolean OR p.org_ref = $8::uuid)
	  ORDER BY p.id LIMIT $9::int`,
		q.MinLon, q.MinLat, q.MaxLon, q.MaxLat, q.All, units(q.Units), q.CoopOnly, q.Coop, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SharedPlot
	for rows.Next() {
		var p SharedPlot
		var area string
		if err := rows.Scan(&p.ID, &p.Source, &p.AnchorID, &p.OrgRef, &p.GeoJSON, &area, &p.CommuneCode); err != nil {
			return nil, err
		}
		if p.AreaHa, err = decOf(area); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
