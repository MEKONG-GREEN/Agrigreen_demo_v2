// GIẢ LẬP HTX tự nhận quyền neo và ký thỏa thuận chia sẻ (#318) — Application API pf/party /v1/htx-claim*. Một neo HTX tạm
// do App Khuyến nông lập cho Nút của persona quản lý HTX. Hành vi giữ đúng máy chủ ở những điểm màn hình dựa vào: MST khác
// neo → 422 cooperative.htx_anchor_mst_mismatch; ký không chọn nhóm → 422; nhận quyền lần hai cùng tài khoản → phát lại;
// thu hồi: lý do 10–500 ký tự, cấp quyền của Nút khác → 404.
import { normalizeMST } from "@/admin/htxAnchors";
import type { FieldGroup, HTXAgreementGrant, HTXClaimState } from "@/htx/claim";
import { hexId, htxCoop } from "./data";
import { uuidv7 } from "../idempotency";
import { hasRole, json, nowIso, problem, validation, type Route } from "./http";

type Body = Record<string, unknown>;

const MST = "1800318002";
const TEMPLATE: HTXClaimState["agreement"]["template"] = [
  { field_group: "profile", group: 1, default: true, label: "Hồ sơ HTX: địa chỉ trụ sở, ngày thành lập, diện tích đăng ký, vị trí trụ sở, số nông hộ xã viên" },
  { field_group: "production", group: 2, default: true, label: "Số liệu sản xuất tổng hợp theo HTX: số thửa và tổng diện tích, vụ đang mở, sản lượng, tiến độ quy trình" },
  { field_group: "representative", group: 3, default: false, label: "Người đại diện (họ tên, số điện thoại)" },
  { field_group: "plots", group: 3, default: false, label: "Danh sách thửa của HTX (không hình học, không theo hộ)" },
];
const ORDER: FieldGroup[] = ["profile", "production", "representative", "plots"];

let state: HTXClaimState | null = null;
let report: Record<string, unknown> | null = null;

function current(): HTXClaimState {
  if (state) return state;
  const coop = htxCoop();
  state = {
    anchor: {
      anchor_id: hexId(93180, "a318"),
      anchor_key: MST,
      mst: MST,
      temporary: false,
      status: "provisional",
      created_by: "kn",
      org_ref: coop.api.ref,
      agreement_ref: null,
      confirmation_status: "unconfirmed",
      confirmation_label: "Chưa xác nhận",
      claimed_at: null,
    },
    agreement: { offered: true, grantee_label: "App Khuyến nông", purpose_code: "khuyen-nong", template: TEMPLATE },
    grants: [],
  };
  return state;
}

const manager = (p: Parameters<typeof hasRole>[0]) => hasRole(p, "coop_manager") && !!p.me.org;
const vnDate = () => new Date(Date.now() + 7 * 3_600_000).toISOString().slice(0, 10).replace(/-/g, "");

export const htxClaimRoutes: Route[] = [
  {
    method: "GET",
    pattern: /^\/v1\/htx-claim$/,
    handler: ({ persona }) => {
      if (!manager(persona)) return problem(403, "forbidden", "Không có quyền");
      return json(current());
    },
  },
  {
    method: "POST",
    pattern: /^\/v1\/htx-claim$/,
    handler: ({ persona, body }) => {
      if (!manager(persona)) return problem(403, "forbidden", "Không có quyền");
      const st = current();
      const b = (body ?? {}) as Body;
      const agr = (b.agreement ?? {}) as Body;
      const accepted = agr.accepted === true;
      const raw = Array.isArray(agr.field_groups) ? (agr.field_groups as string[]) : [];
      if (raw.some((g) => !ORDER.includes(g as FieldGroup)) || (accepted && raw.length === 0) || (!accepted && raw.length > 0))
        return validation([{ field: "agreement.field_groups", reason: "≥ 1 nhóm khi ký; không chọn nhóm khi không ký" }]);
      if (st.anchor.status === "claimed") return json({ ...report, replayed: true });
      const mst = normalizeMST(String(b.mst ?? ""));
      if (!mst) return problem(422, "cooperative.htx_anchor_mst_malformed", "Mã số thuế không đúng dạng");
      if (mst !== st.anchor.mst) return problem(422, "cooperative.htx_anchor_mst_mismatch", "Mã số thuế đã xác minh khác mã số thuế của neo");
      const at = nowIso();
      st.anchor = { ...st.anchor, status: "claimed", confirmation_status: "confirmed", confirmation_label: "Đã xác nhận", claimed_at: at };
      st.agreement = { ...st.agreement, offered: false };
      report = { anchor_id: st.anchor.anchor_id, replayed: false, confirmation: { before: "unconfirmed", after: "confirmed" }, event_id: uuidv7() };
      if (accepted) {
        const groups = ORDER.filter((g) => raw.includes(g));
        const ref = `TTCS-KN/${MST}/${vnDate()}`;
        const g: HTXAgreementGrant = {
          grant_id: uuidv7(),
          status: "active",
          field_groups: groups,
          agreement_ref: ref,
          purpose_code: "khuyen-nong",
          valid_from: at,
          valid_to: new Date(Date.now() + 5 * 365 * 86_400_000).toISOString(),
          approved_at: at,
          revoked_at: null,
          revoke_reason: null,
        };
        st.anchor.agreement_ref = ref;
        st.grants = [g];
        report.agreement = { agreement_ref: ref, grant_id: g.grant_id, field_groups: groups };
      }
      return json(report);
    },
  },
  {
    method: "POST",
    pattern: /^\/v1\/htx-claim\/grants\/([^/]+)\/revoke$/,
    handler: ({ persona, params, body }) => {
      if (!manager(persona)) return problem(403, "forbidden", "Không có quyền");
      const g = current().grants.find((x) => x.grant_id === params[0]);
      if (!g) return problem(404, "party.share_grant_not_found", "Không tìm thấy cấp quyền chia sẻ");
      const reason = String(((body ?? {}) as Body).reason ?? "").trim();
      if ([...reason].length < 10 || [...reason].length > 500) return validation([{ field: "reason", reason: "10–500 ký tự" }]);
      if (g.status !== "revoked") Object.assign(g, { status: "revoked", revoked_at: nowIso(), revoke_reason: reason });
      return json(g);
    },
  },
];
