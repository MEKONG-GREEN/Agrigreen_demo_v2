// HTX tự nhận quyền neo và ký thỏa thuận chia sẻ (#318, ADR-0061 mục 2 bước 2, 4, 6; phụ lục A) — logic thuần của màn
// /htx/nhan-quyen: nhóm trường chọn sẵn theo mẫu, thân yêu cầu POST /v1/htx-claim, nhãn hiển thị.
import type { components } from "@/api/generated/application";
import { normalizeMST } from "@/admin/htxAnchors";

export type HTXClaimState = components["schemas"]["HTXClaimState"];
export type HTXAgreementGrant = components["schemas"]["HTXAgreementGrant"];
export type FieldGroup = HTXAgreementGrant["field_groups"][number];
type TemplateItem = HTXClaimState["agreement"]["template"][number];

export const FIELD_GROUP_LABEL: Record<FieldGroup, string> = {
  profile: "Hồ sơ HTX",
  production: "Số liệu sản xuất tổng hợp",
  representative: "Người đại diện",
  plots: "Danh sách thửa",
};

export const GRANT_STATUS_LABEL: Record<HTXAgreementGrant["status"], string> = {
  proposed: "Chờ duyệt",
  active: "Đang chia sẻ",
  revoked: "Đã thu hồi",
};

/** Nhóm chọn sẵn của mẫu (nhóm 1–2); nhóm 3 HTX tích riêng. */
export function defaultGroups(template: readonly TemplateItem[]): FieldGroup[] {
  return template.filter((t) => t.default).map((t) => t.field_group);
}

export interface ClaimDraft {
  mst: string;
  sign: boolean;
  groups: FieldGroup[];
}

export type ClaimBody = { mst: string; agreement: { accepted: boolean; field_groups: FieldGroup[] } };

/** Kiểm nháp trước khi gửi: MST đúng dạng; ký thì ≥ 1 nhóm. Không ký thì không gửi nhóm. */
export function validateClaim(d: ClaimDraft): { ok: true; body: ClaimBody } | { ok: false; errors: Partial<Record<"mst" | "groups", string>> } {
  const errors: Partial<Record<"mst" | "groups", string>> = {};
  const mst = normalizeMST(d.mst);
  if (!mst) errors.mst = "Mã số thuế gồm 10 chữ số (hoặc 10 + 3 số chi nhánh)";
  if (d.sign && d.groups.length === 0) errors.groups = "Chọn ít nhất một nhóm dữ liệu để chia sẻ";
  if (!mst || errors.groups) return { ok: false, errors };
  return { ok: true, body: { mst, agreement: { accepted: d.sign, field_groups: d.sign ? d.groups : [] } } };
}

/** Lý do thu hồi: 10–500 ký tự (như máy chủ). */
export function reasonError(reason: string): string | null {
  const n = [...reason.trim()].length;
  return n < 10 || n > 500 ? "Lý do 10–500 ký tự" : null;
}
