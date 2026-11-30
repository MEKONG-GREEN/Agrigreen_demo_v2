"use client";

import { useState, type FormEvent } from "react";
import { unwrap } from "@/api/client";
import { newIdempotencyKey } from "@/api/idempotency";
import type { ApiProblem } from "@/api/problem";
import { useAuth } from "@/auth/AuthProvider";
import { ProblemAlert } from "@/components/ProblemAlert";
import { Empty, Loading, PageHead } from "@/components/ui";
import {
  defaultGroups,
  FIELD_GROUP_LABEL,
  GRANT_STATUS_LABEL,
  reasonError,
  validateClaim,
  type FieldGroup,
  type HTXAgreementGrant,
  type HTXClaimState,
} from "@/htx/claim";
import { formatDate, formatDateTime } from "@/lib/format";
import { toApiProblem, useAsync } from "@/lib/useAsync";

const CREATED_BY: Record<HTXClaimState["anchor"]["created_by"], string> = { kn: "App Khuyến nông", mkg: "Mekong Green" };

function ClaimForm({ st, onDone }: { st: HTXClaimState; onDone: () => void }) {
  const { api } = useAuth();
  const agr = st.agreement;
  const [mst, setMst] = useState("");
  const [sign, setSign] = useState(false);
  const [groups, setGroups] = useState<FieldGroup[]>(() => defaultGroups(agr.template));
  const [touched, setTouched] = useState(false);
  const [busy, setBusy] = useState(false);
  const [problem, setProblem] = useState<ApiProblem | null>(null);
  const [key, setKey] = useState(newIdempotencyKey);
  const v = validateClaim({ mst, sign: agr.offered && sign, groups });
  const changed = () => setKey(newIdempotencyKey());
  const toggle = (g: FieldGroup) => {
    setGroups((x) => (x.includes(g) ? x.filter((y) => y !== g) : [...x, g]));
    changed();
  };
  const submit = async (e: FormEvent) => {
    e.preventDefault();
    setTouched(true);
    if (!v.ok) return;
    setBusy(true);
    setProblem(null);
    try {
      await unwrap(api.POST("/v1/htx-claim", { params: { header: { "Idempotency-Key": key } }, body: v.body }));
      onDone();
    } catch (err) {
      setProblem(toApiProblem(err));
    } finally {
      setBusy(false);
    }
  };
  const err = touched && !v.ok ? v.errors : {};
  return (
    <form className="card sec stack" style={{ gap: 12 }} onSubmit={(e) => void submit(e)} aria-label="Nhận quyền HTX">
      <b>Nhận quyền HTX theo mã số thuế</b>
      <div className="field" style={{ maxWidth: 320 }}>
        <label htmlFor="nq-mst">Mã số thuế của HTX</label>
        <input
          id="nq-mst"
          className="input"
          inputMode="numeric"
          value={mst}
          onChange={(e) => {
            setMst(e.target.value);
            changed();
          }}
          aria-invalid={!!err.mst}
        />
        {err.mst ? <span className="small err">{err.mst}</span> : null}
      </div>
      {agr.offered ? (
        <fieldset className="panel stack" style={{ gap: 8 }}>
          <legend>
            <b>Thỏa thuận chia sẻ dữ liệu với {agr.grantee_label}</b>
          </legend>
          <span className="small mute">
            Không ký: {agr.grantee_label} chỉ thấy định danh (mã số thuế, mã neo, xã, trạng thái xác nhận). Ký: chỉ các nhóm được chọn dưới
            đây, ở dạng chỉ đọc, ghi nguồn “do HTX khai”; HTX thu hồi được bất kỳ lúc nào.
          </span>
          <label className="row" style={{ gap: 6 }}>
            <input
              type="checkbox"
              checked={sign}
              onChange={(e) => {
                setSign(e.target.checked);
                changed();
              }}
            />
            Tôi đồng ý ký thỏa thuận chia sẻ dữ liệu với {agr.grantee_label}
          </label>
          <ul className="stack" style={{ gap: 4, listStyle: "none", paddingLeft: 18 }} aria-label="Nhóm dữ liệu chia sẻ">
            {agr.template.map((t) => (
              <li key={t.field_group}>
                <label className="row" style={{ gap: 6, alignItems: "flex-start" }}>
                  <input type="checkbox" disabled={!sign} checked={groups.includes(t.field_group)} onChange={() => toggle(t.field_group)} />
                  <span>
                    <b>
                      Nhóm {t.group} — {FIELD_GROUP_LABEL[t.field_group]}
                    </b>
                    {t.default ? null : <span className="mute small"> (tích riêng)</span>}
                    <div className="small mute">{t.label}</div>
                  </span>
                </label>
              </li>
            ))}
          </ul>
          {err.groups ? <span className="small err">{err.groups}</span> : null}
        </fieldset>
      ) : null}
      {problem ? <ProblemAlert problem={problem} /> : null}
      <div>
        <button type="submit" className="btn btn-p" disabled={busy}>
          {agr.offered && sign ? "Nhận quyền và ký thỏa thuận" : "Nhận quyền"}
        </button>
      </div>
    </form>
  );
}

function GrantRow({ g, onChanged }: { g: HTXAgreementGrant; onChanged: () => void }) {
  const { api } = useAuth();
  const [open, setOpen] = useState(false);
  const [reason, setReason] = useState("");
  const [touched, setTouched] = useState(false);
  const [problem, setProblem] = useState<ApiProblem | null>(null);
  const [key] = useState(newIdempotencyKey);
  const rerr = reasonError(reason);
  const revoke = async () => {
    setTouched(true);
    if (rerr) return;
    setProblem(null);
    try {
      await unwrap(
        api.POST("/v1/htx-claim/grants/{grant_id}/revoke", {
          params: { path: { grant_id: g.grant_id }, header: { "Idempotency-Key": key } },
          body: { reason: reason.trim() },
        }),
      );
      onChanged();
    } catch (e) {
      setProblem(toApiProblem(e));
    }
  };
  return (
    <tr>
      <td>{g.agreement_ref}</td>
      <td>{g.field_groups.map((x) => FIELD_GROUP_LABEL[x]).join(", ")}</td>
      <td>{formatDate(g.valid_to)}</td>
      <td>
        <span className={`chip ${g.status === "active" ? "c-ok" : "c-mute"}`}>{GRANT_STATUS_LABEL[g.status]}</span>
        {g.revoked_at ? <div className="small mute">Thu hồi {formatDateTime(g.revoked_at)}: {g.revoke_reason}</div> : null}
      </td>
      <td>
        {g.status === "active" ? (
          open ? (
            <div className="stack" style={{ gap: 6 }}>
              <label className="small" htmlFor={`ly-do-${g.grant_id}`}>
                Lý do thu hồi
              </label>
              <input id={`ly-do-${g.grant_id}`} className="input" value={reason} onChange={(e) => setReason(e.target.value)} />
              {touched && rerr ? <span className="small err">{rerr}</span> : null}
              {problem ? <ProblemAlert problem={problem} /> : null}
              <div className="row">
                <button type="button" className="btn btn-d btn-sm" onClick={() => void revoke()}>
                  Xác nhận thu hồi
                </button>
                <button type="button" className="btn btn-o btn-sm" onClick={() => setOpen(false)}>
                  Hủy
                </button>
              </div>
            </div>
          ) : (
            <button type="button" className="btn btn-o btn-sm" onClick={() => setOpen(true)}>
              Thu hồi
            </button>
          )
        ) : null}
      </td>
    </tr>
  );
}

/**
 * Nhận quyền HTX và chia sẻ dữ liệu (#318, ADR-0061 mục 2 bước 2, 4, 6): quản lý HTX nhận quyền neo HTX tạm do App Khuyến nông
 * lập theo mã số thuế (gọi sổ định danh ở lõi), ký thỏa thuận chia sẻ theo nhóm dữ liệu (nhóm 1–2 chọn sẵn, nhóm 3 tích riêng),
 * xem và thu hồi cấp quyền. Nguồn: GET/POST /v1/htx-claim, POST /v1/htx-claim/grants/{grant_id}/revoke.
 */
export default function HTXClaimPage() {
  const { api } = useAuth();
  const st = useAsync(() => unwrap(api.GET("/v1/htx-claim")), [api]);
  const d = st.data;
  return (
    <>
      <PageHead title="Nhận quyền HTX & chia sẻ dữ liệu" subtitle="Định danh HTX theo mã số thuế ở nền dùng chung; HTX quyết định dữ liệu chia sẻ" />
      {st.loading && !d ? <Loading /> : null}
      {st.error ? <ProblemAlert problem={st.error} onRetry={st.reload} /> : null}
      {d ? (
        <>
          <div className="card sec" aria-label="Neo HTX">
            <dl className="row" style={{ gap: 24 }}>
              <div>
                <dt className="small mute">Mã neo</dt>
                <dd>{d.anchor.anchor_key}</dd>
              </div>
              <div>
                <dt className="small mute">Bên lập</dt>
                <dd>{CREATED_BY[d.anchor.created_by]}</dd>
              </div>
              <div>
                <dt className="small mute">Trạng thái</dt>
                <dd>
                  <span className={`chip ${d.anchor.confirmation_status === "confirmed" ? "c-ok" : "c-warn"}`}>{d.anchor.confirmation_label}</span>
                  {d.anchor.claimed_at ? <span className="small mute"> {formatDateTime(d.anchor.claimed_at)}</span> : null}
                </dd>
              </div>
              {d.anchor.agreement_ref ? (
                <div>
                  <dt className="small mute">Mã thỏa thuận</dt>
                  <dd>{d.anchor.agreement_ref}</dd>
                </div>
              ) : null}
            </dl>
          </div>
          {d.anchor.status === "provisional" ? <ClaimForm st={d} onDone={st.reload} /> : null}
          <div className="card sec">
            <b>Cấp quyền chia sẻ dữ liệu của HTX</b>
            {d.grants.length === 0 ? (
              <Empty>Chưa chia sẻ dữ liệu nào — bên lập neo chỉ thấy định danh HTX.</Empty>
            ) : (
              <table className="tbl" aria-label="Cấp quyền chia sẻ dữ liệu">
                <thead>
                  <tr>
                    <th>Mã thỏa thuận</th>
                    <th>Nhóm dữ liệu</th>
                    <th>Hiệu lực đến</th>
                    <th>Trạng thái</th>
                    <th />
                  </tr>
                </thead>
                <tbody>
                  {d.grants.map((g) => (
                    <GrantRow key={g.grant_id} g={g} onChanged={st.reload} />
                  ))}
                </tbody>
              </table>
            )}
          </div>
        </>
      ) : null}
    </>
  );
}
