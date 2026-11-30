# CGH là hệ thứ tư riêng (NDC-CGH-BOUNDARY #334)

Người dùng quyết ngày 30/11/2026: `pf/mechanization` (Bản đồ số cơ giới hóa, app `CGH`) là hệ nghiệp vụ thứ tư, ngang App KN, App HTX và MKG. CGH chỉ trao đổi với hệ khác qua lõi. Căn cứ: báo cáo rà soát [mkg-ranh-gioi-2026-11.md](mkg-ranh-gioi-2026-11.md) mục 2 (D-03, D-05, D-24, D-39), mục 6; ADR-0061 bổ sung 30/11. Cổng kiểm: `go run ./tools/sysboundary` (CGH là hệ `cgh` trong `tools/sysboundary/boundary.yaml`).

## 1. Trao đổi của CGH sau gói này

| Hướng | Hợp đồng | Mã |
|---|---|---|
| HTX → CGH: diện tích vụ (FN-07, QT-03) | Sự kiện `pf.cropcycle.coop_season_area.changed/v1`, giải bằng kiểu sinh `contracts/events` (#326) | `internal/platform/mechanization/app/areasync.go` |
| CGH → lõi `pf/party`: tổng số máy của HTX cho cảnh báo vô hiệu hóa HTX (FN-XA-03.03) | Cổng lõi `partyport.CoopMachineCounts`: lõi khai, CGH cài, gốc lắp ráp nối (`cmd/api-platform/assembly/modules.go`) | `app/machine_count.go`, `module.go` |
| CGH → lõi `pf/reports`, `pf/metrics`, `pf/party` | Cổng lõi `mechanizationsrc.ReportData`, `metricsport.Source`, `partyport.DepartmentUsage`; view công bố `pf_mechanization_pub.*` | `module.go` |

`pf/mechanization` không còn import port của `pf/cooperative` (mã không phải test): hai cạnh import D-03 đã gỡ, baseline sysboundary 38 → 36. Test hợp đồng `areasync_contract_test.go` và test tích hợp vẫn dùng `cooperative/port` để đối chiếu payload; quy tắc import của cổng không xét tệp `_test.go`.

Còn lại, ngoài gói này:
- Mẫu thông báo CGH trong `pf/notify` (D-05: `notify/domain/templates.go`, `app/consume.go`, `module.go` import `mechanization/port`) chuyển sang đăng ký qua `notify.Deps.Kinds/Builders/Renderers` ở #327 NDC-MKG-NOTIFY-REG, cùng mẫu HTX/MRV.
- Cạnh `wire` của gốc lắp ráp (`cmd/api-platform/assembly/modules.go`, `consumers.go`, `cmd/worker/reports.go`) là chỗ nối nhiều hệ trong một tiến trình, gỡ khi tách đơn vị triển khai.
- `cooperativeport.MachineCounts` (`internal/platform/cooperative/port/port.go`) là cổng của hệ HTX, nay không có bên cài. Khi HTX cần tổng số máy (kế hoạch W3.3) thì đọc view công bố của CGH (`pf_mechanization_pub`), không qua port.
- Màn khai báo máy của KN (`/v1/kn/machine-counts*`, FN-XA-03.04) đang đặt trong `pf/mechanization`; hệ KN nằm ngoài cổng sysboundary (cổng riêng `knboundary`) và chuyển sang APP_KN_v1.0 theo PA1.

## 2. Nhóm người dùng và vai

| Nhóm | Vai | Quyền | Ghi chú |
|---|---|---|---|
| Cục KTHT | `cgh_viewer` | Xem bản đồ cơ giới hóa toàn vùng, cân đối, báo cáo (Application API); trang đích `/cgh` | `app/CGH/app.yaml` `landing` |
| Quản trị CGH do Mekong Green vận hành | `cgh_admin` | Ghi dữ liệu chủ, vụ mùa, chạy cân đối (Admin API, bắt buộc TOTP) | Hằng `authz.RoleCGHAdmin` (#326) |
| Tác nhân hệ thống nhận diện tích vụ | `cgh_sync` | Chỉ là tác nhân ghi sổ (`port.SyncActorRef`) khi áp sự kiện FN-07; không đăng nhập | FN-07 nhận qua sự kiện, không gọi API |

Người dùng HTX, MKG, KN không có vai CGH. Super Admin Mekong Green (`platform_admin`) quản trị như mọi hệ.

## 3. Đề xuất realm (chưa áp dụng, chờ người dùng xác nhận)

Hiện các vai CGH nằm trong realm `agrigreen` (`deploy/compose/keycloak/agrigreen-realm.json`), web `/cgh` dùng client `agrigreen-web-ops` chung với nền tảng (D-39, D-41). Đề xuất, theo mẫu realm `kn` của #320:

1. Realm riêng `cgh` trên cùng instance Keycloak, chỉ cho hai nhóm người dùng ở mục 2: vai `cgh_viewer`, `cgh_admin` (TOTP bắt buộc theo vai).
2. Client `agrigreen-cgh-web` (PKCE) cho màn `/cgh`, audience riêng; API của CGH chỉ nhận token realm `cgh`, token realm khác bị 401.
3. Không tạo tài khoản hay client cho `cgh_sync`: giữ làm hằng tác nhân ghi sổ, bỏ vai realm khi chuyển.
4. Màn `/cgh` ở lại `apps/web-ops` hay tách web riêng: chờ quyết D-39.

Gói này không đổi realm, client hay route.
