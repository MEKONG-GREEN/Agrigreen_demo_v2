import { describe, expect, it } from "vitest";
import { defaultGroups, reasonError, validateClaim } from "./claim";

describe("#318 nhận quyền HTX + thỏa thuận chia sẻ", () => {
  const template = [
    { field_group: "profile", group: 1, default: true, label: "" },
    { field_group: "production", group: 2, default: true, label: "" },
    { field_group: "representative", group: 3, default: false, label: "" },
    { field_group: "plots", group: 3, default: false, label: "" },
  ] as const;

  it("nhóm 1–2 chọn sẵn, nhóm 3 không", () => {
    expect(defaultGroups([...template])).toEqual(["profile", "production"]);
  });

  it("chuẩn hóa MST, ký thì gửi nhóm, không ký thì không gửi nhóm", () => {
    expect(validateClaim({ mst: "1800 318 002", sign: true, groups: ["profile", "plots"] })).toEqual({
      ok: true,
      body: { mst: "1800318002", agreement: { accepted: true, field_groups: ["profile", "plots"] } },
    });
    expect(validateClaim({ mst: "1800318002", sign: false, groups: ["profile"] })).toEqual({
      ok: true,
      body: { mst: "1800318002", agreement: { accepted: false, field_groups: [] } },
    });
  });

  it("MST sai dạng, ký mà không chọn nhóm → lỗi", () => {
    const r = validateClaim({ mst: "12345", sign: true, groups: [] });
    expect(r.ok).toBe(false);
    if (!r.ok) expect(Object.keys(r.errors).sort()).toEqual(["groups", "mst"]);
  });

  it("lý do thu hồi 10–500 ký tự", () => {
    expect(reasonError("ngắn")).not.toBeNull();
    expect(reasonError("HTX dừng chia sẻ với KN")).toBeNull();
    expect(reasonError("x".repeat(501))).not.toBeNull();
  });
});
