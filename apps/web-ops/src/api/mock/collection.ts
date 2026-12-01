// ============================================================================
// BACKEND GIẢ LẬP sổ song phương MKG ↔ HTX ở lõi (NDC-MKG-VALVE-BILATERAL #330, ADR-0034) — phía HTX /v1/bilateral/*:
//  - cặp song phương của Nút HTX người gọi (lập cặp với tenant MKG);
//  - bản ghi của cặp theo seq: lịch gom (collection_schedule), bảng kê số cuộn (roll_count_statement) MKG ghi;
//  - quản lý HTX xác nhận / phản đối (htx_roll_confirmation) đúng một revision bảng kê có trong cặp (mkg_rolls khớp).
// Dữ liệu TỔNG HỢP (R-95): số cuộn, ngày gom sinh tất định — không phải số liệu thật của MKG.
// ============================================================================
import { uuidv7 } from "../idempotency";
import type { BilateralPair, BilateralRecord } from "../types";
import { htxCoop, plotsOf } from "./data";
import { hasRole, json, nowIso, problem, validation, type Route } from "./http";
import type { MockPersona } from "./personas";

const MKG_TENANT = "0199c8a0-0000-7000-8000-00000000a330";
const day = (offset: number) => new Date(Date.now() + offset * 86_400_000).toISOString().slice(0, 10);

const PAIRS: BilateralPair[] = [];
const RECORDS: BilateralRecord[] = [];
let seeded = false;

function add(pair: string, contract: string, side: "a" | "b", record: Record<string, unknown>) {
  const seq = RECORDS.filter((r) => r.pair_id === pair).length + 1;
  RECORDS.push({
    id: uuidv7(),
    pair_id: pair,
    seq,
    contract: `${contract}.v1`,
    entity_key: String(record.confirmation_ref ?? record.statement_ref ?? record.schedule_ref ?? ""),
    author_side: side,
    channel: side === "a" ? "api" : "app",
    record: record as BilateralRecord["record"],
    payload_sha256: "0".repeat(64),
    recorded_at: nowIso(),
  });
}

function ensure() {
  if (seeded) return;
  seeded = true;
  const coop = htxCoop();
  const htx = coop.api.ref;
  const pair = uuidv7(Date.now() - 95_000_000);
  PAIRS.push({ pair_id: pair, htx_ref: htx, counterparty_tenant_id: MKG_TENANT, active: true, since: nowIso(), terminated_at: null });
  const commune = coop.api.admin_unit_code ?? "00000";
  const sched = [uuidv7(Date.now() - 90_000_000), uuidv7(Date.now() - 89_000_000)];
  add(pair, "collection_schedule", "a", { schedule_ref: sched[0], htx_ref: htx, commune_code: commune, window_from: day(-3), window_to: day(1), status: "planned", revision: 1 });
  add(pair, "collection_schedule", "a", { schedule_ref: sched[0], htx_ref: htx, commune_code: commune, window_from: day(-3), window_to: day(1), status: "in_progress", revision: 3 });
  add(pair, "collection_schedule", "a", { schedule_ref: sched[1], htx_ref: htx, commune_code: commune, window_from: day(6), window_to: day(10), status: "planned", revision: 1 });
  const plots = plotsOf(coop).filter((p) => p.properties.status === "active").slice(0, 4);
  const rolls = [118, 96, 140, 75];
  plots.forEach((p, i) => {
    const ref = uuidv7(Date.now() - 80_000_000 + i);
    const stmt = (revision: number, n: number) => ({
      statement_ref: ref,
      schedule_ref: sched[0],
      htx_ref: htx,
      plot_ref: p.properties.ref,
      season_ref: null,
      collected_on: day(-2 + (i % 2)),
      rolls: n,
      revision,
    });
    add(pair, "roll_count_statement", "a", stmt(1, i === 2 ? 142 : (rolls[i] ?? 60)));
    // Bảng kê thứ 2: HTX đã xác nhận; thứ 3: MKG sửa (bản 2) sau khi HTX xác nhận bản 1.
    if (i === 1 || i === 2) {
      add(pair, "htx_roll_confirmation", "b", {
        confirmation_ref: uuidv7(),
        statement_ref: ref,
        statement_revision: 1,
        htx_ref: htx,
        plot_ref: p.properties.ref,
        mkg_rolls: i === 2 ? 142 : rolls[i],
        outcome: "confirmed",
        htx_rolls: null,
        reason: null,
        responded_at: nowIso(),
        supersedes_confirmation_ref: null,
      });
    }
    if (i === 2) add(pair, "roll_count_statement", "a", stmt(2, rolls[i] ?? 60));
  });
}

/** Nút HTX của quản lý HTX; null = không phải người quản lý HTX (403 như máy chủ). */
function htxOf(p: MockPersona): string | null {
  return hasRole(p, "coop_manager") && p.me.org?.ref ? p.me.org.ref : null;
}

const notHTX = () => problem(403, "cooperative.bilateral_not_htx", "Chỉ người quản lý HTX (đơn vị công tác là Nút HTX có hồ sơ) thao tác luồng song phương");
const pairMissing = () => problem(403, "integration.pair_missing", "Không có cặp song phương đang hiệu lực giữa bên gọi và HTX này");
const field = (r: BilateralRecord, k: string) => (r.record as Record<string, unknown>)[k];

export const collectionRoutes: Route[] = [
  {
    method: "GET",
    pattern: /^\/v1\/bilateral\/pairs$/,
    handler: ({ persona }) => {
      ensure();
      const htx = htxOf(persona);
      if (!htx) return notHTX();
      return json({ items: PAIRS.filter((p) => p.htx_ref === htx) });
    },
  },
  {
    method: "POST",
    pattern: /^\/v1\/bilateral\/pairs$/,
    handler: ({ persona, body }) => {
      ensure();
      const htx = htxOf(persona);
      if (!htx) return notHTX();
      const cp = String((body as { counterparty_tenant_id?: string } | null)?.counterparty_tenant_id ?? "");
      if (!/^[0-9a-f-]{36}$/i.test(cp)) return validation([{ field: "counterparty_tenant_id", reason: "UUID" }]);
      const cur = PAIRS.find((p) => p.htx_ref === htx && p.counterparty_tenant_id === cp);
      if (cur?.active) return problem(409, "cooperative.bilateral_pair_state", "Cặp song phương đã ở trạng thái này");
      const pair: BilateralPair = { pair_id: cur?.pair_id ?? uuidv7(), htx_ref: htx, counterparty_tenant_id: cp, active: true, since: nowIso(), terminated_at: null };
      if (cur) Object.assign(cur, pair);
      else PAIRS.push(pair);
      return json(pair, 201);
    },
  },
  {
    method: "GET",
    pattern: /^\/v1\/bilateral\/pairs\/([\w-]+)\/records$/,
    handler: ({ params, url, persona }) => {
      ensure();
      const htx = htxOf(persona);
      if (!htx) return notHTX();
      if (!PAIRS.some((p) => p.pair_id === params[0] && p.htx_ref === htx)) return pairMissing();
      const after = Number(url.searchParams.get("after") ?? 0);
      const limit = Number(url.searchParams.get("limit") ?? 100);
      const items = RECORDS.filter((r) => r.pair_id === params[0] && r.seq > after).slice(0, limit);
      return json({ items, next_after: items.at(-1)?.seq ?? after });
    },
  },
  {
    method: "POST",
    pattern: /^\/v1\/bilateral\/confirmations$/,
    handler: ({ persona, body }) => {
      ensure();
      const htx = htxOf(persona);
      if (!htx) return notHTX();
      const b = (body ?? {}) as Record<string, unknown>;
      if (b.htx_ref !== htx) return validation([{ field: "htx_ref", reason: "phải là HTX của người gọi" }]);
      const st = RECORDS.find(
        (r) => r.contract === "roll_count_statement.v1" && field(r, "statement_ref") === b.statement_ref && field(r, "revision") === b.statement_revision,
      );
      if (!st) return problem(422, "cooperative.bilateral_statement_unknown", "Không có bảng kê số cuộn (statement_ref, statement_revision) này trong cặp của HTX");
      if (field(st, "rolls") !== b.mkg_rolls) return problem(422, "cooperative.bilateral_rolls_mismatch", "mkg_rolls phải bằng số cuộn của revision bảng kê được phản hồi");
      if (b.outcome === "disputed" && (b.htx_rolls == null || !b.reason)) return validation([{ field: "htx_rolls", reason: "phản đối phải có htx_rolls và reason" }]);
      if (!PAIRS.find((p) => p.pair_id === st.pair_id)?.active) return pairMissing();
      add(st.pair_id, "htx_roll_confirmation", "b", b);
      return json(RECORDS[RECORDS.length - 1], 201);
    },
  },
];
