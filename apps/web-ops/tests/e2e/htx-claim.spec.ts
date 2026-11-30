import { expect, test } from "@playwright/test";
import { loginAs } from "./helpers";

// NDC-HTX-CLAIM-AGREEMENT (#318, ADR-0061 mục 2 bước 2, 4, 6): quản lý HTX nhận quyền neo do App Khuyến nông lập theo mã số
// thuế, ký thỏa thuận chia sẻ (nhóm 1–2 chọn sẵn, nhóm 3 tích riêng), xem và thu hồi cấp quyền.

test("nhận quyền theo MST, ký thỏa thuận với nhóm đã chọn, rồi thu hồi", async ({ page }) => {
  await loginAs(page, "htx", "/htx/nhan-quyen");
  await expect(page.getByRole("heading", { name: "Nhận quyền HTX & chia sẻ dữ liệu" })).toBeVisible();
  await expect(page.getByText("Chưa xác nhận")).toBeVisible();
  await expect(page.getByText("Chưa chia sẻ dữ liệu nào")).toBeVisible();

  const form = page.getByRole("form", { name: "Nhận quyền HTX" });
  const groups = form.getByRole("list", { name: "Nhóm dữ liệu chia sẻ" }).getByRole("checkbox");
  // Chưa ký: các nhóm khóa; nhóm 1–2 chọn sẵn, nhóm 3 không.
  await expect(groups).toHaveCount(4);
  await expect(groups.nth(0)).toBeDisabled();
  await expect(groups.nth(0)).toBeChecked();
  await expect(groups.nth(1)).toBeChecked();
  await expect(groups.nth(2)).not.toBeChecked();
  await expect(groups.nth(3)).not.toBeChecked();

  await form.getByLabel("Mã số thuế của HTX").fill("1800 318 999");
  await form.getByRole("checkbox", { name: /Tôi đồng ý ký thỏa thuận/ }).check();
  await groups.nth(3).check(); // nhóm 3: danh sách thửa
  await form.getByRole("button", { name: "Nhận quyền và ký thỏa thuận" }).click();
  await expect(form.getByRole("alert")).toContainText(/khác mã số thuế của neo/);

  await form.getByLabel("Mã số thuế của HTX").fill("1800 318 002");
  await form.getByRole("button", { name: "Nhận quyền và ký thỏa thuận" }).click();
  await expect(page.getByText("Đã xác nhận")).toBeVisible();
  await expect(form).toHaveCount(0);

  const table = page.getByRole("table", { name: "Cấp quyền chia sẻ dữ liệu" });
  const row = table.getByRole("row").filter({ hasText: "TTCS-KN/1800318002/" });
  await expect(row).toContainText("Hồ sơ HTX, Số liệu sản xuất tổng hợp, Danh sách thửa");
  await expect(row).toContainText("Đang chia sẻ");

  await row.getByRole("button", { name: "Thu hồi" }).click();
  await row.getByLabel("Lý do thu hồi").fill("ngắn");
  await row.getByRole("button", { name: "Xác nhận thu hồi" }).click();
  await expect(row).toContainText("Lý do 10–500 ký tự");
  await row.getByLabel("Lý do thu hồi").fill("HTX dừng chia sẻ hồ sơ với KN");
  await row.getByRole("button", { name: "Xác nhận thu hồi" }).click();
  await expect(row).toContainText("Đã thu hồi");
  await expect(row).toContainText("HTX dừng chia sẻ hồ sơ với KN");
});

test("không ký: chỉ nhận quyền, không có cấp quyền chia sẻ", async ({ page }) => {
  await loginAs(page, "htx", "/htx/nhan-quyen");
  const form = page.getByRole("form", { name: "Nhận quyền HTX" });
  await form.getByLabel("Mã số thuế của HTX").fill("1800318002");
  await form.getByRole("button", { name: "Nhận quyền", exact: true }).click();
  await expect(page.getByText("Đã xác nhận")).toBeVisible();
  await expect(page.getByText("Chưa chia sẻ dữ liệu nào")).toBeVisible();
});
