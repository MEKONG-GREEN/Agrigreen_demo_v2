import { describe, expect, it } from "vitest";
import type { BilateralRecord } from "@/api/types";
import { confirmationBody, deriveCollection, statementState, summarizeStatements, validateResponse, type CollectionStatement } from "./collection";

function stmt(over: Partial<CollectionStatement> = {}): CollectionStatement {
  return {
    pairId: "p1",
    htxRef: "h1",
    statementRef: "s1",
    plotRef: "l1",
    collectedOn: "2026-09-28",
    rolls: 40,
    revision: 1,
    recordedAt: "2026-09-28T10:00:00Z",
    response: null,
    ...over,
  };
}

const resp = (revision: number, outcome: "confirmed" | "disputed") => ({
  confirmationRef: "c1",
  revision,
  outcome,
  htxRolls: null,
  reason: null,
  respondedAt: "2026-09-29T00:00:00Z",
});

let seq = 0;
function rec(contract: string, record: Record<string, unknown>, side: "a" | "b" = "a"): BilateralRecord {
  seq++;
  return {
    id: `r${seq}`,
    pair_id: "p1",
    seq,
    contract: `${contract}.v1`,
    entity_key: "k",
    author_side: side,
    channel: side === "a" ? "api" : "app",
    record: record as BilateralRecord["record"],
    payload_sha256: "0".repeat(64),
    recorded_at: `2026-09-28T10:00:${String(seq).padStart(2, "0")}Z`,
  };
}

describe("RB-6 chiều mua trên sổ song phương ở lõi (#330)", () => {
  it("dựng lịch gom và bảng kê hiện hành từ bản ghi của cặp: revision lớn nhất thắng, phản hồi mới nhất gắn vào bảng kê", () => {
    seq = 0;
    const st = { statement_ref: "s1", htx_ref: "h1", plot_ref: "l1", collected_on: "2026-09-28" };
    const { schedules, statements } = deriveCollection([
      rec("collection_schedule", { schedule_ref: "c1", commune_code: "31117", window_from: "2026-10-01", window_to: "2026-10-05", status: "planned", revision: 1 }),
      rec("roll_count_statement", { ...st, rolls: 46, revision: 1 }),
      rec("htx_roll_confirmation", { confirmation_ref: "f1", statement_ref: "s1", statement_revision: 1, outcome: "confirmed", htx_rolls: null, reason: null }, "b"),
      rec("collection_schedule", { schedule_ref: "c1", commune_code: "31117", window_from: "2026-10-01", window_to: "2026-10-05", status: "in_progress", revision: 3 }),
      rec("roll_count_statement", { ...st, rolls: 44, revision: 2 }),
    ]);
    expect(schedules).toHaveLength(1);
    expect(schedules[0]).toMatchObject({ scheduleRef: "c1", status: "in_progress", revision: 3 });
    expect(statements).toHaveLength(1);
    const s = statements[0];
    if (!s) throw new Error("thiếu bảng kê");
    expect(s).toMatchObject({ statementRef: "s1", rolls: 44, revision: 2, htxRef: "h1", plotRef: "l1" });
    expect(s.response).toMatchObject({ confirmationRef: "f1", revision: 1, outcome: "confirmed" });
    expect(statementState(s)).toBe("revised");
  });

  it("trạng thái: chờ, đã xác nhận, tranh chấp, MKG đã sửa", () => {
    expect(statementState(stmt())).toBe("pending");
    expect(statementState(stmt({ response: resp(1, "confirmed") }))).toBe("confirmed");
    expect(statementState(stmt({ response: resp(1, "disputed") }))).toBe("disputed");
    expect(statementState(stmt({ revision: 2, response: resp(1, "confirmed") }))).toBe("revised");
  });

  it("kiểm như máy chủ", () => {
    const s = stmt();
    expect(validateResponse(s, { outcome: "confirmed", htxRolls: "", reason: "" })).toBeNull();
    expect(validateResponse(s, { outcome: "disputed", htxRolls: "", reason: "Đếm lại thiếu 2 cuộn" })).toMatch(/số cuộn/);
    expect(validateResponse(s, { outcome: "disputed", htxRolls: "40", reason: "Đếm lại thiếu 2 cuộn" })).toMatch(/bằng số MKG/);
    expect(validateResponse(s, { outcome: "disputed", htxRolls: "38", reason: "" })).toMatch(/lý do/);
    expect(validateResponse(s, { outcome: "disputed", htxRolls: "38", reason: "gọi 0912345678" })).toMatch(/điện thoại/);
    expect(validateResponse(s, { outcome: "disputed", htxRolls: "38", reason: "Đếm lại thiếu 2 cuộn" })).toBeNull();
    const answered = stmt({ response: resp(1, "confirmed") });
    expect(validateResponse(answered, { outcome: "confirmed", htxRolls: "", reason: "" })).toMatch(/lý do thay đổi/);
  });

  it("thân POST /v1/bilateral/confirmations: bản ghi htx_roll_confirmation cho revision đang xem, thay phản hồi trước", () => {
    expect(confirmationBody(stmt({ revision: 3 }), { outcome: "confirmed", htxRolls: "12", reason: "" }, "f9", "2026-09-29T08:00:00.000Z")).toEqual({
      confirmation_ref: "f9",
      statement_ref: "s1",
      statement_revision: 3,
      htx_ref: "h1",
      plot_ref: "l1",
      mkg_rolls: 40,
      outcome: "confirmed",
      htx_rolls: null,
      reason: null,
      responded_at: "2026-09-29T08:00:00.000Z",
      supersedes_confirmation_ref: null,
    });
    const body = confirmationBody(stmt({ response: resp(1, "confirmed") }), { outcome: "disputed", htxRolls: "38", reason: " Thiếu 2 cuộn ở bờ " }, "f10", "t");
    expect(body).toMatchObject({ outcome: "disputed", htx_rolls: 38, reason: "Thiếu 2 cuộn ở bờ", supersedes_confirmation_ref: "c1" });
  });

  it("tóm tắt", () => {
    const sum = summarizeStatements([stmt(), stmt({ response: resp(1, "disputed") }), stmt({ revision: 2, response: resp(1, "confirmed") })]);
    expect(sum).toEqual({ total: 3, pending: 2, disputed: 1, rolls: 120 });
  });
});
