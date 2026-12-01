// Thu gom rơm MKG phía HTX (G3-2, RB-6 chiều mua) trên SỔ SONG PHƯƠNG ở lõi (NDC-MKG-VALVE-BILATERAL #330, ADR-0034):
// lịch gom (collection_schedule) và bảng kê số cuộn (roll_count_statement) do MKG ghi vào cặp song phương của HTX;
// quản lý HTX xác nhận hoặc phản đối bằng bản ghi htx_roll_confirmation (POST /v1/bilateral/confirmations). Sổ chỉ ghi
// thêm: bản sửa của MKG là revision lớn hơn, phản hồi sau thay phản hồi trước (supersedes_confirmation_ref). Quy tắc kiểm
// giống máy chủ — máy chủ vẫn kiểm lại từng lời gọi.
import type { BilateralRecord } from "@/api/types";

export type ScheduleStatus = "planned" | "confirmed" | "in_progress" | "completed" | "cancelled";

export const SCHEDULE_STATUS: Record<ScheduleStatus, { text: string; cls: string }> = {
  planned: { text: "Dự kiến", cls: "c-info" },
  confirmed: { text: "Đã chốt", cls: "c-ok" },
  in_progress: { text: "Đang gom", cls: "c-warn" },
  completed: { text: "Đã gom xong", cls: "c-ok" },
  cancelled: { text: "Đã hủy", cls: "c-bad" },
};

/** Lịch gom hiện hành (revision lớn nhất) của một schedule_ref. */
export interface CollectionSchedule {
  scheduleRef: string;
  communeCode: string;
  windowFrom: string;
  windowTo: string;
  status: ScheduleStatus;
  revision: number;
  recordedAt: string;
}

/** Phản hồi của HTX (htx_roll_confirmation). */
export interface CollectionResponse {
  confirmationRef: string;
  revision: number;
  outcome: "confirmed" | "disputed";
  htxRolls: number | null;
  reason: string | null;
  respondedAt: string;
}

/** Bảng kê hiện hành (revision lớn nhất) của một statement_ref + phản hồi mới nhất của HTX. */
export interface CollectionStatement {
  pairId: string;
  htxRef: string;
  statementRef: string;
  plotRef: string;
  collectedOn: string;
  rolls: number;
  revision: number;
  recordedAt: string;
  response: CollectionResponse | null;
}

type Rec = Record<string, unknown>;
const str = (r: Rec, k: string) => (typeof r[k] === "string" ? (r[k] as string) : "");
const num = (r: Rec, k: string) => (typeof r[k] === "number" ? (r[k] as number) : 0);
const contractOf = (c: string) => c.replace(/\.v\d+$/, "");

/** Dựng lịch gom và bảng kê hiện hành từ bản ghi của cặp. */
export function deriveCollection(records: BilateralRecord[]): { schedules: CollectionSchedule[]; statements: CollectionStatement[] } {
  const schedules = new Map<string, CollectionSchedule>();
  const statements = new Map<string, CollectionStatement>();
  const responses = new Map<string, CollectionResponse>();
  for (const r of [...records].sort((a, b) => a.seq - b.seq)) {
    const x = r.record as unknown as Rec;
    switch (contractOf(r.contract)) {
      case "collection_schedule": {
        const ref = str(x, "schedule_ref");
        const cur = schedules.get(ref);
        if (!cur || num(x, "revision") >= cur.revision)
          schedules.set(ref, {
            scheduleRef: ref,
            communeCode: str(x, "commune_code"),
            windowFrom: str(x, "window_from"),
            windowTo: str(x, "window_to"),
            status: str(x, "status") as ScheduleStatus,
            revision: num(x, "revision"),
            recordedAt: r.recorded_at,
          });
        break;
      }
      case "roll_count_statement": {
        const ref = str(x, "statement_ref");
        const cur = statements.get(ref);
        if (!cur || num(x, "revision") >= cur.revision)
          statements.set(ref, {
            pairId: r.pair_id,
            htxRef: str(x, "htx_ref"),
            statementRef: ref,
            plotRef: str(x, "plot_ref"),
            collectedOn: str(x, "collected_on"),
            rolls: num(x, "rolls"),
            revision: num(x, "revision"),
            recordedAt: r.recorded_at,
            response: null,
          });
        break;
      }
      case "htx_roll_confirmation":
        responses.set(str(x, "statement_ref"), {
          confirmationRef: str(x, "confirmation_ref"),
          revision: num(x, "statement_revision"),
          outcome: str(x, "outcome") === "disputed" ? "disputed" : "confirmed",
          htxRolls: typeof x.htx_rolls === "number" ? x.htx_rolls : null,
          reason: typeof x.reason === "string" ? x.reason : null,
          respondedAt: str(x, "responded_at"),
        });
        break;
    }
  }
  for (const [ref, resp] of responses) {
    const s = statements.get(ref);
    if (s) s.response = resp;
  }
  const byRecent = <T extends { recordedAt: string }>(a: T, b: T) => (a.recordedAt < b.recordedAt ? 1 : a.recordedAt > b.recordedAt ? -1 : 0);
  return { schedules: [...schedules.values()].sort(byRecent), statements: [...statements.values()].sort(byRecent) };
}

export type StatementState = "pending" | "confirmed" | "disputed" | "revised";

/** Trạng thái hiển thị: chờ phản hồi / đã xác nhận / đang tranh chấp / MKG đã sửa (cần phản hồi lại). */
export function statementState(s: CollectionStatement): StatementState {
  if (!s.response) return "pending";
  if (s.response.revision !== s.revision) return "revised";
  return s.response.outcome;
}

export const STATEMENT_STATE: Record<StatementState, { text: string; cls: string }> = {
  pending: { text: "Chờ HTX xác nhận", cls: "c-warn" },
  confirmed: { text: "Đã xác nhận", cls: "c-ok" },
  disputed: { text: "Đang tranh chấp", cls: "c-bad" },
  revised: { text: "MKG đã sửa — cần xác nhận lại", cls: "c-warn" },
};

export interface ResponseDraft {
  outcome: "confirmed" | "disputed";
  htxRolls: string;
  reason: string;
}

const PII = /(?:\+?84|0)?\d(?:[\s.-]?\d){8,11}/;

/** null = hợp lệ; ngược lại là thông báo lỗi (tiếng Việt). */
export function validateResponse(s: CollectionStatement, d: ResponseDraft): string | null {
  const reason = d.reason.trim();
  const superseding = !!s.response && s.response.revision === s.revision;
  if (reason && PII.test(reason)) return "Lý do không được chứa số điện thoại hoặc số CCCD.";
  if (reason && (reason.length < 10 || reason.length > 500)) return "Lý do cần từ 10 đến 500 ký tự.";
  if (d.outcome === "disputed") {
    if (!/^\d+$/.test(d.htxRolls.trim())) return "Tranh chấp cần nhập số cuộn HTX đếm được (≥ 0).";
    if (Number(d.htxRolls) === s.rolls) return "Số cuộn HTX bằng số MKG — hãy chọn Xác nhận.";
    if (!reason) return "Tranh chấp cần ghi lý do (10–500 ký tự).";
  }
  if (superseding && !reason) return "Đã có phản hồi cho bảng kê này — ghi lý do thay đổi (10–500 ký tự).";
  return null;
}

/** Thân POST /v1/bilateral/confirmations — một bản ghi htx_roll_confirmation v1 cho revision đang xem. */
export function confirmationBody(s: CollectionStatement, d: ResponseDraft, confirmationRef: string, respondedAt: string) {
  const reason = d.reason.trim();
  return {
    confirmation_ref: confirmationRef,
    statement_ref: s.statementRef,
    statement_revision: s.revision,
    htx_ref: s.htxRef,
    plot_ref: s.plotRef,
    mkg_rolls: s.rolls,
    outcome: d.outcome,
    htx_rolls: d.outcome === "disputed" ? Number(d.htxRolls) : null,
    reason: reason || null,
    responded_at: respondedAt,
    supersedes_confirmation_ref: s.response?.confirmationRef ?? null,
  };
}

export function summarizeStatements(items: CollectionStatement[]) {
  let pending = 0;
  let disputed = 0;
  let rolls = 0;
  for (const s of items) {
    const st = statementState(s);
    if (st === "pending" || st === "revised") pending++;
    if (st === "disputed") disputed++;
    rolls += s.rolls;
  }
  return { total: items.length, pending, disputed, rolls };
}
