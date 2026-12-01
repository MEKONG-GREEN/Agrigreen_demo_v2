"use client";

import { useMemo, useState } from "react";
import { unwrap } from "@/api/client";
import { newIdempotencyKey, uuidv7 } from "@/api/idempotency";
import type { ApiProblem } from "@/api/problem";
import type { BilateralPair, BilateralRecord } from "@/api/types";
import { useAuth } from "@/auth/AuthProvider";
import { Dialog } from "@/components/Dialog";
import { Icon } from "@/components/Icon";
import { ProblemAlert } from "@/components/ProblemAlert";
import { Empty, Loading, PageHead } from "@/components/ui";
import {
  confirmationBody,
  deriveCollection,
  SCHEDULE_STATUS,
  STATEMENT_STATE,
  statementState,
  summarizeStatements,
  validateResponse,
  type CollectionStatement,
  type ResponseDraft,
} from "@/htx/collection";
import { formatDate, formatDateTime } from "@/lib/format";
import { toApiProblem, useAsync } from "@/lib/useAsync";

const PAGE = 1000;
const UUID = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * Thu gom rơm MKG phía HTX (G3-2, RB-6 chiều mua) trên sổ song phương ở lõi (NDC-MKG-VALVE-BILATERAL #330, ADR-0034):
 * MKG ghi lịch gom và bảng kê số cuộn đã gom trên từng lô vào cặp song phương của HTX; quản lý HTX xác nhận hoặc phản đối
 * (số cuộn + lý do) theo bản mới nhất — MKG đọc phản hồi qua feed của cặp. Chỉ hai bên của cặp thấy; chỉ số cuộn: không có
 * khối lượng cân, giá hay khách hàng của MKG.
 */
export default function CollectionPage() {
  const { api } = useAuth();
  const [status, setStatus] = useState<"" | "pending" | "confirmed" | "disputed">("");
  const [open, setOpen] = useState<CollectionStatement | null>(null);
  const [notice, setNotice] = useState<string | null>(null);
  const pairs = useAsync(async () => (await unwrap(api.GET("/v1/bilateral/pairs", {}))).items, [api]);
  const records = useAsync(async () => {
    const out: BilateralRecord[] = [];
    for (const p of pairs.data ?? []) {
      for (let after = 0; ; ) {
        const pg = await unwrap(api.GET("/v1/bilateral/pairs/{pair_id}/records", { params: { path: { pair_id: p.pair_id }, query: { after, limit: PAGE } } }));
        out.push(...pg.items);
        if (pg.items.length < PAGE) break;
        after = pg.next_after;
      }
    }
    return out;
  }, [api, pairs.data]);
  const derived = useMemo(() => deriveCollection(records.data ?? []), [records.data]);
  const items = derived.statements.filter((s) => {
    const st = statementState(s);
    return !status || (status === "pending" ? st === "pending" || st === "revised" : st === status);
  });
  const sum = summarizeStatements(derived.statements);
  const active = (pairs.data ?? []).filter((p) => p.active);

  return (
    <>
      <PageHead title="Thu gom rơm MKG" subtitle="Lịch gom và bảng kê số cuộn Mekong Green gửi cho HTX — xác nhận hoặc phản đối số cuộn đã gom trên từng lô" />
      <div className="alert alert-info small" style={{ marginBottom: 14 }} role="note">
        <Icon name="info" />
        <span>
          Dữ liệu thu gom là sổ song phương giữa HTX và Mekong Green: chỉ hai bên thấy. Bảng kê chỉ có số cuộn MKG đã xếp ghe/xe trên từng lô; khi MKG
          sửa số, bảng kê có phiên bản mới và HTX cần xác nhận lại. Phản hồi được MKG đọc để đối soát chiều mua.
        </span>
      </div>
      {notice ? (
        <div className="alert alert-ok small" role="status" style={{ marginBottom: 14 }}>
          {notice}
        </div>
      ) : null}

      <section className="card sec" aria-labelledby="pair-h">
        <h2 id="pair-h" className="h3">
          Cặp song phương
        </h2>
        {pairs.error ? <ProblemAlert problem={pairs.error} onRetry={pairs.reload} /> : null}
        {pairs.loading && !pairs.data ? <Loading /> : null}
        {(pairs.data ?? []).length > 0 ? (
          <ul className="small" aria-label="Cặp song phương của HTX">
            {(pairs.data ?? []).map((p: BilateralPair) => (
              <li key={p.pair_id}>
                Đối tác {p.counterparty_tenant_id.slice(0, 8)} —{" "}
                {p.active ? `đang hiệu lực từ ${p.since ? formatDateTime(p.since) : "—"}` : `đã chấm dứt ${p.terminated_at ? formatDateTime(p.terminated_at) : ""}`}
              </li>
            ))}
          </ul>
        ) : null}
        {pairs.data && active.length === 0 ? (
          <EstablishPair
            onDone={() => {
              setNotice("Đã lập cặp song phương — MKG gửi được lịch gom và bảng kê cho HTX.");
              pairs.reload();
            }}
          />
        ) : null}
      </section>

      <section className="card sec" aria-labelledby="sched-h">
        <h2 id="sched-h" className="h3">
          Lịch gom
        </h2>
        {records.error ? <ProblemAlert problem={records.error} onRetry={records.reload} /> : null}
        {records.loading && !records.data ? <Loading /> : null}
        {derived.schedules.length > 0 ? (
          <div className="tbl-wrap">
            <table className="tbl">
              <caption className="sr-only">Lịch gom rơm của MKG</caption>
              <thead>
                <tr>
                  <th scope="col">Khung ngày gom</th>
                  <th scope="col">Xã</th>
                  <th scope="col">Trạng thái</th>
                  <th scope="col">Cập nhật</th>
                </tr>
              </thead>
              <tbody>
                {derived.schedules.map((s) => (
                  <tr key={s.scheduleRef}>
                    <td>
                      {formatDate(s.windowFrom)} – {formatDate(s.windowTo)}
                    </td>
                    <td>{s.communeCode}</td>
                    <td>
                      <span className={`chip ${SCHEDULE_STATUS[s.status]?.cls ?? "c-info"}`}>{SCHEDULE_STATUS[s.status]?.text ?? s.status}</span>
                    </td>
                    <td className="small mute">
                      {formatDateTime(s.recordedAt)} · bản {s.revision}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : null}
        {records.data && derived.schedules.length === 0 ? <Empty>Chưa có lịch gom của MKG.</Empty> : null}
      </section>

      <section className="card sec" aria-labelledby="stmt-h">
        <h2 id="stmt-h" className="h3">
          Bảng kê số cuộn
        </h2>
        <form className="row" role="search" aria-label="Lọc bảng kê" style={{ marginBottom: 12, alignItems: "flex-end" }} onSubmit={(e) => e.preventDefault()}>
          <div className="field">
            <label htmlFor="st-status">Trạng thái</label>
            <select id="st-status" className="select" value={status} onChange={(e) => setStatus(e.target.value as typeof status)}>
              <option value="">Tất cả</option>
              <option value="pending">Chờ HTX xác nhận</option>
              <option value="confirmed">Đã xác nhận</option>
              <option value="disputed">Đang tranh chấp</option>
            </select>
          </div>
          <span className="small mute" role="status" style={{ paddingBottom: 8 }}>
            {sum.total} bảng kê · {sum.pending} chờ xác nhận{sum.disputed ? ` · ${sum.disputed} tranh chấp` : ""} · {sum.rolls.toLocaleString("vi-VN")} cuộn
          </span>
        </form>
        {items.length > 0 ? (
          <div className="tbl-wrap">
            <table className="tbl">
              <caption className="sr-only">Bảng kê số cuộn MKG đã gom</caption>
              <thead>
                <tr>
                  <th scope="col">Lô ruộng</th>
                  <th scope="col">Ngày gom</th>
                  <th scope="col">Số cuộn MKG</th>
                  <th scope="col">Trạng thái</th>
                  <th scope="col">Phản hồi của HTX</th>
                  <th scope="col">Thao tác</th>
                </tr>
              </thead>
              <tbody>
                {items.map((s) => {
                  const st = statementState(s);
                  const pairActive = active.some((p) => p.pair_id === s.pairId);
                  return (
                    <tr key={s.statementRef}>
                      <td>
                        <b>{s.plotRef.slice(0, 8)}</b>
                      </td>
                      <td>{formatDate(s.collectedOn)}</td>
                      <td>
                        {s.rolls.toLocaleString("vi-VN")} cuộn
                        <div className="mute small">bản {s.revision}</div>
                      </td>
                      <td>
                        <span className={`chip ${STATEMENT_STATE[st].cls}`}>{STATEMENT_STATE[st].text}</span>
                      </td>
                      <td className="small">
                        {s.response ? (
                          <>
                            {s.response.outcome === "confirmed" ? "Xác nhận" : `Tranh chấp: HTX đếm ${s.response.htxRolls ?? "?"} cuộn`} (bản {s.response.revision})
                            {s.response.reason ? <div className="mute">Lý do: {s.response.reason}</div> : null}
                          </>
                        ) : (
                          <span className="mute">—</span>
                        )}
                      </td>
                      <td>
                        {pairActive ? (
                          <button type="button" className="btn btn-o btn-sm" onClick={() => setOpen(s)} aria-label={`Phản hồi bảng kê lô ${s.plotRef.slice(0, 8)}`}>
                            {st === "pending" || st === "revised" ? "Xác nhận / tranh chấp" : "Sửa phản hồi"}
                          </button>
                        ) : (
                          <span className="mute small">Cặp đã chấm dứt</span>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        ) : null}
        {records.data && items.length === 0 ? <Empty>Chưa có bảng kê số cuộn.</Empty> : null}
      </section>

      {open ? (
        <RespondDialog
          statement={open}
          onClose={() => setOpen(null)}
          onDone={(msg) => {
            setOpen(null);
            setNotice(msg);
            records.reload();
          }}
        />
      ) : null}
    </>
  );
}

function EstablishPair({ onDone }: { onDone: () => void }) {
  const { api } = useAuth();
  const [tenant, setTenant] = useState("");
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ApiProblem | null>(null);
  const [touched, setTouched] = useState(false);
  const err = UUID.test(tenant.trim()) ? null : "Nhập mã tenant của Mekong Green (UUID do MKG cung cấp).";
  const submit = async () => {
    setTouched(true);
    if (err) return;
    setBusy(true);
    setProblem(null);
    try {
      await unwrap(
        api.POST("/v1/bilateral/pairs", { params: { header: { "Idempotency-Key": newIdempotencyKey() } }, body: { counterparty_tenant_id: tenant.trim() } }),
      );
      onDone();
    } catch (e) {
      setProblem(toApiProblem(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <form className="row" aria-label="Lập cặp song phương" style={{ alignItems: "flex-end" }} onSubmit={(e) => (e.preventDefault(), void submit())}>
      <div className="field">
        <label htmlFor="pair-tenant">Mã tenant Mekong Green</label>
        <input id="pair-tenant" className="input" value={tenant} aria-invalid={touched && !!err} aria-describedby="pair-err" onChange={(e) => setTenant(e.target.value)} />
      </div>
      <button type="submit" className="btn btn-p btn-sm" disabled={busy}>
        {busy ? "Đang lập…" : "Lập cặp với MKG"}
      </button>
      {touched && err ? (
        <span id="pair-err" className="err" role="alert">
          {err}
        </span>
      ) : null}
      {problem ? <ProblemAlert problem={problem} /> : null}
    </form>
  );
}

function RespondDialog({ statement: s, onClose, onDone }: { statement: CollectionStatement; onClose: () => void; onDone: (msg: string) => void }) {
  const { api } = useAuth();
  const [d, setD] = useState<ResponseDraft>({ outcome: "confirmed", htxRolls: "", reason: "" });
  const [touched, setTouched] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ApiProblem | null>(null);
  const [key, setKey] = useState(newIdempotencyKey);
  const [ref, setRef] = useState(() => uuidv7());
  const err = validateResponse(s, d);
  const edit = (patch: Partial<ResponseDraft>) => {
    setD((x) => ({ ...x, ...patch }));
    setKey(newIdempotencyKey());
    setRef(uuidv7());
  };
  const lot = s.plotRef.slice(0, 8);
  const submit = async () => {
    setTouched(true);
    if (err) return;
    setBusy(true);
    setProblem(null);
    try {
      await unwrap(
        api.POST("/v1/bilateral/confirmations", {
          params: { header: { "Idempotency-Key": key } },
          body: confirmationBody(s, d, ref, new Date().toISOString()),
        }),
      );
      onDone(d.outcome === "confirmed" ? `Đã xác nhận ${s.rolls} cuộn — lô ${lot}.` : `Đã gửi tranh chấp — lô ${lot}.`);
    } catch (e) {
      setProblem(toApiProblem(e));
    } finally {
      setBusy(false);
    }
  };
  return (
    <Dialog
      title={`Phản hồi bảng kê lô ${lot}`}
      onClose={onClose}
      actions={
        <button type="button" className={`btn ${d.outcome === "disputed" ? "btn-d" : "btn-p"} btn-sm`} disabled={busy} onClick={() => void submit()}>
          {busy ? "Đang gửi…" : d.outcome === "confirmed" ? "Gửi xác nhận" : "Gửi tranh chấp"}
        </button>
      }
    >
      <div className="stack" style={{ gap: 10 }}>
        <p className="small">
          MKG ghi <b>{s.rolls} cuộn</b> gom ngày {formatDate(s.collectedOn)} (bản {s.revision}).
        </p>
        <fieldset className="field">
          <legend>Kết quả</legend>
          <label className="row small">
            <input type="radio" name="outcome" checked={d.outcome === "confirmed"} onChange={() => edit({ outcome: "confirmed" })} /> Xác nhận đúng số MKG
          </label>
          <label className="row small">
            <input type="radio" name="outcome" checked={d.outcome === "disputed"} onChange={() => edit({ outcome: "disputed" })} /> Tranh chấp — HTX đếm khác
          </label>
        </fieldset>
        {d.outcome === "disputed" ? (
          <div className="field">
            <label htmlFor="resp-rolls">Số cuộn HTX đếm được</label>
            <input id="resp-rolls" className="input" inputMode="numeric" value={d.htxRolls} onChange={(e) => edit({ htxRolls: e.target.value })} />
          </div>
        ) : null}
        <div className="field">
          <label htmlFor="resp-reason">Lý do{d.outcome === "disputed" || s.response?.revision === s.revision ? "" : " (tùy chọn)"}</label>
          <textarea id="resp-reason" className="textarea" value={d.reason} aria-invalid={touched && !!err} aria-describedby="resp-err" onChange={(e) => edit({ reason: e.target.value })} />
        </div>
        {touched && err ? (
          <span id="resp-err" className="err" role="alert">
            {err}
          </span>
        ) : null}
        {problem ? <ProblemAlert problem={problem} /> : null}
      </div>
    </Dialog>
  );
}
