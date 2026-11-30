# Ranh giới MKG ↔ HTX ↔ lõi (NDC-MKG-BOUNDARY-AUDIT)

**Gói:** NDC-MKG-BOUNDARY-AUDIT (#324) · **Ngày:** 30/11/2026 · **Mã nguồn kiểm:** `origin/dev` `d2c58de7` · **Căn cứ:** ADR-0061 mục "Bổ sung 30/11/2026" (bản đề xuất ở `kn-handoff/ADR-DE-XUAT-0061-nen-dung-chung-20261129.md`, dòng 188–217; bản gộp vào repo là `docs/adr/0061-nen-dung-chung.md` của gói #315, chưa vào `dev`).

Đây là gói **chỉ đọc**. Không sửa mã, không mở issue. Tài liệu trả lời bốn câu: (1) mỗi module thuộc lõi chung, hệ HTX hay hệ MKG; (2) các chỗ MKG, HTX và lõi đang gọi hoặc đọc trực tiếp nhau; (3) hợp đồng thay thế cho từng chỗ; (4) các gói tách đề xuất cho MKG.

## Tóm tắt

1. Phần backend MKG (`internal/mkg/*`) đã tách khá sạch. Nó không import `internal/platform/*`: archlint cưỡng chế luật R-03 (`tools/archlint/boundary.go:142-166`). MKG có cụm DB riêng (`migrations/mkg`), đơn vị triển khai riêng (`api-internal`, `worker-internal`, `ingest`) và frontend riêng (`app/MKG/app.yaml:33-35`).
2. Chỗ dính thật nằm **trong vùng nền tảng**. Mã phục vụ MKG đang nằm trong các module `pf/*`: `pf/cropcycle` là van thu gom MKG ↔ HTX, cộng `pf/geo` hub_valve, `pf/mrv` collection_evidence, `pf/apiclient` BilateralLedger/collection_volume/hub_capacity, `pf/waterway` partner route và `pf/simulation`.
3. Sau W3.3, `pf/cropcycle` chỉ còn van MKG ↔ HTX và sản phẩm dữ liệu `collection_volume` (`internal/platform/cropcycle/module.go:1-4`). Mô tả "mùa vụ, nhật ký" ở `app/HTX/app.yaml:9` đã lỗi thời.
4. **Lệch chủ hợp đồng `_pub`:** `pf_cropcycle_pub.v1_season_event` / `v1_harvest_declaration` (chủ `pf/cropcycle`) và `pf_geo_pub.v1_plot_event` / `v1_plot_boundary` / `v1_layer_geometry` (chủ `pf/geo`, lõi) thực ra đọc bảng HTX `pf_coop.*`. Lý do: migration W3.3 chuyển bảng bằng `ALTER … SET SCHEMA` (pf `000124:40-46,90-101` + pf `000132:49-50,57,61`). `pf/metrics` (lõi) đọc các view này.
5. Bốn tệp lõi mà ADR-0061 bổ sung 30/11 (mục 3) nêu là "đọc thẳng `pf_coop`" thực ra chỉ **nhắc `pf_coop` trong chú thích**. Phụ thuộc thật có dạng port: lõi khai interface mang khái niệm HTX (`CoopProfiles`, `BilateralLedger`) và HTX cài đặt. Chỗ đọc SQL thật từ lõi sang HTX là mục 4 ở trên.
6. Lõi gắn tên MKG vào khái niệm chung. Vai đối tác của lõi tên là `mkg_sync` (`internal/platform/party/port/sharing.go:203`). Loại cấp quyền `htx_collection_responses` nằm trong lõi `pf/party` (`sharing.go:131`).
7. Trao đổi MKG ↔ HTX về bảng kê đang chạy **hai đường song song**:
   - van `collection_*` → `pf_cropcycle` (pf `000040`), rồi `GET /v1/partner/htx-collection/responses`;
   - sổ song phương `pf_coop.bilateral_record` qua cổng tích hợp (`/v1/feeds/bilateral`).
8. `pf/notify`, `pf/metrics`, `pf/reports` và `pf/mechanization` import port của `pf/cooperative` hoặc `pf/cropcycle` chỉ để lấy **kiểu payload sự kiện hoặc hằng vai**, không gọi hành vi. Có thể thay bằng kiểu sinh từ `contracts/events` và hằng ở `internal/shared/authz`.
9. Danh tính:
   - MKG, HTX và lõi chung realm `agrigreen`;
   - `api-platform` và `api-internal` dùng **chung audience `agrigreen-api`** (`deploy/compose/docker-compose.yml:46-48,321,358`), nên token của người dùng MKG cũng qua được bước xác thực của `api-platform`;
   - `mkg-field-app` dùng issuer mặc định chung của gói `agrigreen_mobile`.
10. Đề xuất 9 gói `NDC-MKG-*` (mục 4). Gói đầu tiên là cổng CI chốt baseline. Gói lớn nhất là gộp van vào sổ song phương ở lõi và gỡ `pf/cropcycle`. Ba điểm xếp nhóm cần người dùng quyết (mục 5).

## Phương pháp

- Import: chạy `go list -f '{{.ImportPath}}|{{.Imports}}' ./internal/platform/... ./internal/mkg/...` rồi gom theo module. Lấy dòng bằng `git grep -n '"…/internal/(platform|mkg)/'` trên tệp không phải `_test.go`. Kết quả: 280 dòng import chéo module, 0 dòng `mkg → platform`.
- Schema: `git grep -n -o '\b(pf_|mkg_|k_ref|ts_)[a-z_]+\.'` trong Go không test. Loại các dòng chỉ là chú thích. Đối chiếu migration `000124` (view `_pub` v1) và `000132` (W3.3 chuyển schema).
- Sự kiện: lấy từ `provides.events` / `consumes.events` của `module.yaml`, `contracts/publication`, `contracts/events*`, và `cmd/api-platform/assembly/consumers.go`.
- HTTP: route trong `internal/platform/*/handler`, adapter trong `internal/mkg/*/adapter`, và bảng ngừng dùng `cmd/api-platform/assembly/partnerlegacy.go`.
- Web/app: đọc `apps/web-internal/src/config.ts`, `apps/web-ops/src/app/**`, `apps/mkg-field-app`, `packages/agrigreen_mobile`.
- Danh tính: đọc `deploy/compose/keycloak/agrigreen-realm.json` và `deploy/compose/docker-compose.yml`.
- Số dòng ghi `tệp:dòng` là theo `d2c58de7`.

## 1. Xếp module

Ba nhóm: **Lõi**, **HTX**, **MKG**.
- **Lõi** là sổ định danh, GIS chung, cấp quyền, Public API + đo lường, và năng lực dùng chung không mang nghiệp vụ.
- **HTX** là hệ HTX: `htx-app`, web `/htx`.
- **MKG** là hệ Mekong Green.

Cột "ADR-0061" ghi module đã được bản bổ sung 30/11 xếp chưa, và xếp vào đâu. Số dòng là của tệp đề xuất trong kn-handoff.

| Module | Nhóm | Lý do | Dẫn nguồn | ADR-0061 |
|---|---|---|---|---|
| `pf/accounts` | Lõi | k/access, tài khoản và gán vai cho mọi hệ. Còn mang nhánh KN (`KNContextResolver`, đọc dự phòng `pf_extension.staff`), ngoài phạm vi gói này | `internal/platform/accounts/module.yaml:5-8,22-24`; `port/kn_context.go:44-47` | Không nhắc |
| `pf/apiclient` | Lõi | Public API, khóa, gói hạn mức, cổng tích hợp. Có ba port nguồn mang khái niệm MKG/HTX (`BilateralLedger`, `CollectionVolumeSource`, `HubCapacitySource`) | `internal/platform/apiclient/module.yaml:6,15-18,28`; `cmd/integration-gateway/assembly/assembly.go:98-102` | Có — lõi (dòng 22, 192 "Public API + đo lường") |
| `pf/content` | Lõi | Tài liệu và cảnh báo dùng chung (cap/content) | `internal/platform/content/module.yaml:5-6` | Không nhắc |
| `pf/cooperative` | HTX | HTX, hộ, thửa, vụ, nhật ký, neo HTX (`pf_coop`) | `internal/platform/cooperative/module.yaml:5,59-61`; `app/HTX/app.yaml:8` | Có — HTX (dòng 192) |
| `pf/cropcycle` | MKG | Sau W3.3 chỉ còn van thu gom MKG ↔ HTX và sản phẩm dữ liệu `collection_volume`. Chỉ tiêu thụ sự kiện `mkg.fieldops.*`. Vai `coop_manager`, `mkg_sync`. Bảng kê phục vụ HTX nên đích là sổ song phương ở lõi (gói 4.6) | `internal/platform/cropcycle/module.go:1-4`; `module.yaml:16-26`; `port/collection.go:20-25` | Có — MKG (dòng 192, 198) |
| `pf/evidence` | Lõi | Tệp minh chứng có nhật ký mở (cap/evidence) | `internal/platform/evidence/module.yaml:5-6` | Có — lõi (dòng 192) |
| `pf/export` | Lõi | Mẫu văn bản, xuất `.docx` (cap/export) | `internal/platform/export/module.yaml:5-6` | Có — lõi (dòng 192) |
| `pf/extdata` | Lõi | Lớp dữ liệu ngoài của bản đồ, không có schema | `internal/platform/extdata/module.yaml:6,20` | Không nhắc |
| `pf/forms` | Lõi | Phát hành/nộp/chốt kỳ (cap/forms) | `internal/platform/forms/module.yaml:5-6` | Có — lõi (dòng 192) |
| `pf/geo` | Lõi | GIS chung: ranh giới hành chính, kho/hub, đường, log GPS, lớp bản đồ. Nhận hub MKG qua van. Thửa đã sang `pf_coop` nhưng view `pf_geo_pub.v1_plot_*` vẫn mang tên geo (mục 2.2) | `internal/platform/geo/module.yaml:5-8,23-34`; `port/wiring.go:24-25` | Có — lõi (dòng 192, 196, 203) |
| `pf/guestlink` | Lõi | Liên kết khách, đang ngủ | `internal/platform/guestlink/module.yaml:5-6`; `app/PF/app.yaml:14` | Không nhắc |
| `pf/kref` | Lõi | Bản chiếu `k_ref`: tổ chức, đơn vị hành chính, cấp quyền. `zones: [pf, mkg]`. Cụm mkg có schema nhưng để trống (W7.4) | `internal/platform/kref/module.yaml:6-7`; `migrations/mkg/000022_mkg_k_ref_relations.up.sql:1-8` | Có — lõi (dòng 6, 192); dòng 197 nêu đọc `pf_coop`, xem mục 2.2 |
| `pf/masterdata` | Lõi | Danh mục, tham số, đơn vị hành chính | `internal/platform/masterdata/module.yaml:5-8,19` | Có — lõi (dòng 192 "đơn vị hành chính") |
| `pf/mechanization` | CGH (hệ thứ tư, mục 6; [cgh-he-rieng](cgh-he-rieng.md)) | App CGH: bản đồ cơ giới hóa cho Cục KTHT, một sản phẩm khách hàng do Mekong Green vận hành (ADR-0009). Không thuộc HTX. Không phải năng lực lõi. Đọc diện tích vụ và số máy của HTX qua port | `app/CGH/app.yaml:4-14`; `internal/platform/mechanization/module.yaml:5,24-27`; `docs/adr/0009-mo-hinh-tenant.md:7` | Nhắc, chưa xếp (dòng 198) |
| `pf/metering` | Lõi | Sổ đo lường Public API, bảng kê | `internal/platform/metering/module.yaml:5-6` | Có — lõi (dòng 22, 192) |
| `pf/metrics` | Lõi | Chỉ số và nhật ký lớp GIS (cap/analytics). Đọc view `_pub` của cropcycle, geo, mechanization. Import port HTX chỉ để lấy kiểu sự kiện | `internal/platform/metrics/module.yaml:5-6,19-33`; `app/consumer.go:12-16,34-37` | Nhắc, chưa xếp (dòng 198) |
| `pf/mrv` | HTX (chờ quyết) | Hồ sơ MRV theo vụ/nhật ký HTX. Nhận bằng chứng thu gom của MKG qua van `mrv_collection_evidence` | `app/HTX/app.yaml:14`; `internal/platform/mrv/module.yaml:5,15-26`; `port/g3.go:20,32` | Không nhắc |
| `pf/notify` | Lõi | Năng lực thông báo dùng chung. Đang giữ mẫu thông báo nghiệp vụ của HTX, MKG, CGH, MRV, metering | `internal/platform/notify/module.yaml:5-6,22-39`; `module.go:218-222` | Có — lõi (dòng 192); dòng 198 nêu import port HTX |
| `pf/party` | Lõi | Sổ tổ chức, cây đơn vị, cấp quyền `share_grant`, đồng ý. Có khái niệm riêng của MKG: `mkg_sync`, `htx_collection_responses`, `ValveGrants` | `internal/platform/party/module.yaml:5-8,64-75`; `port/sharing.go:131,203,261` | Có — lõi (dòng 192 "sổ định danh", `share_grant`) |
| `pf/reports` | Lõi | Mẫu, lịch, xuất báo cáo. Dùng hằng vai của cropcycle và mechanization | `internal/platform/reports/module.yaml:6-8`; `app/policy.go:5-6,16-37` | Không nhắc |
| `pf/simulation` | MKG (chờ quyết) | Mô phỏng chọn Hub thu gom rơm (dom/hubsim). Đây là nghiệp vụ mạng hub của MKG. Không phụ thuộc module nào (`depends: {}`), nguồn cung do gốc lắp ráp nối | `app/SIM/app.yaml:4,11`; `internal/platform/simulation/module.yaml:5,9-11`; `cmd/api-platform/assembly/wiring.go:68-194` | Không nhắc |
| `pf/sync` | Lõi | Đồng bộ ngoại tuyến, thiết bị, xung đột | `internal/platform/sync/module.yaml:5-6` | Có — lõi (dòng 192) |
| `pf/waterway` | Lõi (chờ quyết) | Mạng đường thủy là dữ liệu tham chiếu GIS. Phát cho mọi đối tác qua feed `waterway_routes` (lớp `reference`). MKG logistics và `pf/simulation` đều chỉ đọc | `internal/platform/waterway/module.yaml:5,14-15`; `contracts/integration/README.md` (bảng hợp đồng, dòng `waterway_routes`) | Không nhắc |
| `pf/workflow` | Lõi | Duyệt bốn mắt | `internal/platform/workflow/module.yaml:5-6` | Có — lõi (dòng 192) |
| `mkg/acctbridge` | MKG | Cầu nối kế toán | `internal/mkg/acctbridge/module.yaml:6-7,24` | Có — MKG (dòng 192) |
| `mkg/costing` | MKG | Giá thành, quyết toán HTX (nội bộ MKG) | `internal/mkg/costing/module.yaml:6-7,32` | Có — MKG (dòng 192) |
| `mkg/engine` | MKG | Kho quan sát của engine | `internal/mkg/engine/module.yaml:6-7,21` | Có — MKG (dòng 192) |
| `mkg/fieldops` | MKG | Gom, đếm cuộn, lệnh gom. Bên ghi van `collection_schedule`, `htx_collection_statement`. Bên đọc `/v1/partner/*` và `/v1/feeds/*` | `internal/mkg/fieldops/module.yaml:6-7,22-32` | Có — MKG (dòng 192) |
| `mkg/hub` | MKG | Hub/kho. Bên ghi van `hub_facility`, `hub_capacity` | `internal/mkg/hub/module.yaml:6-7,12-14` | Có — MKG (dòng 192) |
| `mkg/logistics` | MKG | Điều vận xe/ghe. Đọc tuyến đường thủy qua bề mặt đối tác | `internal/mkg/logistics/module.yaml:6-7,12`; `adapter/waterway.go:127` | Có — MKG (dòng 192) |
| `mkg/measurement` | MKG | Cân, đối soát (cụm mkg + ts). Bên ghi van `mrv_collection_evidence` | `internal/mkg/measurement/module.yaml:6-8,25,29,40` | Có — MKG (dòng 192) |
| `mkg/orders` | MKG | Đơn bán/mua, hợp đồng mua rơm | `internal/mkg/orders/module.yaml:6-7,21` | Có — MKG (dòng 192) |

Tổng: 24 module `pf/*` gồm 18 lõi, 1 lõi chờ quyết (`waterway`), 1 HTX (`cooperative`), 1 HTX chờ quyết (`mrv`), 1 MKG (`cropcycle`), 2 MKG chờ quyết (`mechanization`, `simulation`); và 8 module `mkg/*`, đều MKG. Trong 18 module lõi, `pf/notify`, `pf/metrics`, `pf/reports` và `pf/party` còn chứa phụ thuộc hoặc khái niệm nghiệp vụ (mục 2).

## 2. Phụ thuộc chéo và hợp đồng thay thế

Mỗi dòng có mã `D-xx` để các gói ở mục 4 dẫn về. Cột "Hợp đồng thay thế" là đề xuất cho câu (3). "Giữ" nghĩa là đã đi qua hợp đồng đúng mô hình, chỉ cần chỉnh nhỏ hoặc không cần làm gì.

### 2.1 Import port trong tiến trình (vùng `pf`)

| Mã | Từ → tới (nhóm) | Dùng để làm gì | Dẫn nguồn | Hợp đồng thay thế |
|---|---|---|---|---|
| D-01 | `pf/cropcycle` → `pf/cooperative` (MKG → HTX) | Mã thửa của bảng kê (`Plots`). Dữ kiện thửa, mã vụ, tiến độ cho `collection_volume` | `internal/platform/cropcycle/module.go:15,27-32,49-52`; `app/service.go:23,50-66` | View `_pub` do HTX sở hữu (`pf_cooperative_pub.plots/v1`, `seasons/v1` đã có trong `contracts/pubview`), đọc bằng vai `_pub`. Khi van gộp vào sổ song phương (D-30) thì tính `collection_volume` ở lõi từ sổ đó cộng view HTX |
| D-02 | `pf/cropcycle` → `pf/party` (MKG → lõi) | Phạm vi cán bộ, cấp quyền đối tác (`PartnerAccess`, `ValveGrants`) | `internal/platform/cropcycle/module.go:18,43-47`; `handler/collection.go:10` | API lõi (`share_grant`). Giữ hướng phụ thuộc. Đổi tên khái niệm theo D-40 |
| D-03 | `pf/mechanization` → `pf/cooperative` (CGH → HTX) | Diện tích vụ HTX, số máy theo HTX | `internal/platform/mechanization/app/areasync.go:14`; `app/machine_count.go:22`; `module.go:23` | Sự kiện `pf.cropcycle.coop_season_area.changed/v1`, đã tiêu thụ ở `module.yaml:24`, chỉ cần dùng kiểu sinh từ `contracts/events` thay `coopport`. Số máy theo HTX đọc qua view `pf_cooperative_pub.*` mới (HTX công bố) |
| D-04 | `pf/metrics` → `pf/cooperative`, `pf/mechanization`, `pf/waterway`, `pf/geo` (lõi → HTX/CGH) | Chỉ lấy tên và kiểu payload sự kiện cho nhật ký lớp | `internal/platform/metrics/app/consumer.go:12-16,34-37,116-135` | Kiểu sự kiện sinh từ `contracts/events/*.json` (gói dùng chung trong `contracts/`), không import port domain |
| D-05 | `pf/notify` → `pf/cooperative`, `pf/cropcycle`, `pf/mechanization`, `pf/mrv`, `pf/metering` (lõi → HTX/MKG/CGH) | Mẫu thông báo cứng trong lõi (lịch gom, bảng kê, nhật ký, mở vụ, xã viên, CGH, MRV) và danh sách sự kiện tiêu thụ | `internal/platform/notify/module.go:26-30,218-222`; `domain/collection.go:7,29-46`; `domain/cropcycle.go:7-43`; `domain/templates.go:10-13,88-193` | Cơ chế đăng ký đã có (`Deps.Kinds/Builders/Renderers`, `module.go:56-61`): mỗi hệ đăng ký mẫu và sự kiện của mình. Hoặc hệ phát `pf.notify.notification.requested`. Lõi không biết sự kiện nghiệp vụ |
| D-06 | `pf/reports` → `pf/cropcycle`, `pf/mechanization` (lõi → MKG/CGH) | Chỉ lấy hằng vai `coop_manager`, `cgh_*` | `internal/platform/reports/app/policy.go:5-6,16-37`; `app/coop_schedules.go:11,26`; `app/service.go:20,60` | Hằng vai ở `internal/shared/authz`, hoặc vai do hệ đăng ký qua `Policies` (đã có `s.Policies.SchedulerRoles()`) |
| D-07 | `pf/notify` → `pf/cropcycle` (sự kiện MKG đã nhận) | Báo cho quản lý HTX khi có lịch gom hoặc bảng kê MKG | `internal/platform/notify/module.go:219`; `module.yaml:26-27` | Như D-05: hệ chủ sổ song phương (D-30) đăng ký mẫu |
| D-08 | `pf/cooperative` → `pf/reports` (`cropcyclesrc`), `pf/metrics` (HTX → lõi) | HTX cài port nguồn báo cáo và chỉ số | `internal/platform/cooperative/season/app/reportdata.go:12`; `plot/app/metrics.go:12`; `season/app/metrics.go:12` | Giữ. Hướng HTX → port lõi đúng mô hình. Tên gói `cropcyclesrc` nên đổi khi gỡ cropcycle |
| D-09 | Gốc lắp ráp `api-platform` nối `pf/simulation` với `pf/cooperative`, `pf/party`, `pf/geo`, `pf/waterway` (MKG → HTX/lõi) | `SupplySource` đọc nguồn cung HTX × vụ và tọa độ HTX trong tiến trình. `WaterwayRouter` tìm tuyến | `cmd/api-platform/assembly/wiring.go:68-194`; `consumers.go:60` | Feed của cổng tích hợp: `harvest_progress_by_commune`, `cooperative_directory`, `plot_directory`, `season_harvest_dates`, `waterway_routes` (đã có ở `contracts/integration/feeds`). Hub lấy từ `mkg/hub` khi simulation sang vùng mkg (gói 4.7) |
| D-10 | Gốc lắp ráp nối `pf/apiclient` với nguồn của `pf/cropcycle`, `pf/geo`, `pf/cooperative` (lõi ↔ MKG/HTX) | `CollectionVolumeSource`, `HubCapacitySource`, `BilateralLedger` | `cmd/integration-gateway/assembly/assembly.go:80-84,98-102,124`; `cmd/api-platform/assembly/modules.go:460`; `cmd/worker/feeds.go:69` | Giữ dạng port lõi do chủ dữ liệu cài. Riêng `BilateralLedger` chuyển chủ sang lõi (D-30) |

### 2.2 Đọc schema của module khác

| Mã | Từ → tới | Hiện trạng | Dẫn nguồn | Hợp đồng thay thế |
|---|---|---|---|---|
| D-11 | View `pf_cropcycle_pub.v1_season_event`, `v1_harvest_declaration` (chủ MKG) → bảng `pf_coop.season_event`, `pf_coop.harvest_declaration` (HTX) | View tạo ở pf 000124 trên `pf_cropcycle.*`. W3.3 chuyển bảng bằng `SET SCHEMA` nên view bám OID sang `pf_coop` | `migrations/pf/000124_pf_pub_v1.up.sql:40-46`; `migrations/pf/000132_pf_cooperative_move.up.sql:57,61`; `internal/platform/cropcycle/port/pub.go:7-8` | View mới do HTX sở hữu, ví dụ `pf_cooperative_pub.season_event_v1` (migration chỉ thêm), khai trong `contracts/pubview`. Đổi bên đọc. View cũ giữ, ghi ngừng dùng, không DROP |
| D-12 | View `pf_geo_pub.v1_plot_event`, `v1_plot_boundary`, `v1_layer_geometry` (chủ lõi) → bảng `pf_coop.plot_event`, `pf_coop.plot_boundary` (HTX) | Như D-11. Lõi đang công bố dữ liệu HTX dưới tên của mình | `migrations/pf/000124_pf_pub_v1.up.sql:90-101`; `migrations/pf/000132_pf_cooperative_move.up.sql:49-50`; `internal/platform/geo/port/pub.go:7-8` | HTX công bố view thửa (`pf_cooperative_pub.plots/v1` đã có, thêm sự kiện/ranh giới nếu thiếu). Lớp hình học chung của lõi nhận hình học HTX đẩy xuống theo #319 |
| D-13 | `pf/metrics` (lõi) đọc D-11, D-12 và `pf_mechanization_pub.*` | Đọc qua view `_pub`, đúng dạng hợp đồng nhưng sai chủ (D-11, D-12) | `internal/platform/metrics/app/aggjobs.go:14-17`; `app/pubsource.go:136-179,232-288,342-377`; `module.go:43` | Đổi sang view HTX mới sau D-11/D-12. `pf_mechanization_pub` giữ |
| D-14 | Lõi nhắc `pf_coop` trong 4 tệp mà ADR-0061 bổ sung 30/11 (mục 3) liệt kê | Cả bốn chỉ là chú thích hoặc ví dụ khóa, **không có SQL**: `kref/port/port.go:101`, `party/app/coop.go:3`, `internal/shared/shareread/shareread.go:51`, `apiclient/ingest/checksums.go:4`. Phụ thuộc thật là port do HTX cài: `party/port/coop.go:3-8` (`CoopProfiles`), `apiclient/port/bilateral.go:4` (`BilateralLedger`) | như cột Hiện trạng | `CoopProfiles` → view `pf_cooperative_pub.cooperatives/v1` (HTX công bố, #317). `BilateralLedger` → D-30 |
| D-15 | `pf_coop.household_membership` (HTX) có khóa ngoại → `pf_party.org` (lõi) | HTX dựa vào lõi bằng FK chéo schema | `internal/platform/cooperative/member/app/membership_change.go:77-78` | Giữ. Hướng HTX → lõi là hợp lệ, nhưng chặn tách vật lý sau này. Ghi nhận, chưa cần gói |
| D-16 | `pf_party.org.kind` có giá trị `'mkg'`. `pf_coop.htx_anchor*.created_by_kind` có `'mkg'` | MKG là một Nút của sổ tổ chức lõi (đúng). Neo HTX do MKG lập nằm trong schema HTX (lệch như mục 1 của ADR bổ sung) | `migrations/pf/000003_pf_party_orgs.up.sql:29,70`; `migrations/pf/20261013091454_pf_coop_htx_anchor.up.sql:36,68` | Neo sang sổ định danh ở lõi (#316). MKG gọi API neo bằng tài khoản dịch vụ (gói 4.5) |
| D-17 | `mkg/fieldops` nhắc `pf_cropcycle.collection_response` | Chỉ là chú thích. MKG giữ id phản hồi để truy vết, không đọc chéo cụm | `internal/mkg/fieldops/app/htxfeed.go:26-28` | Không cần |

### 2.3 Sự kiện và van công bố

| Mã | Sự kiện (bên phát → bên nhận) | Dẫn nguồn | Hợp đồng thay thế |
|---|---|---|---|
| D-20 | `mkg.hub.facility.published/v1`, `mkg.hub.capacity.published/v1` (`mkg/hub` → `pf/geo` hub_valve) | `internal/mkg/hub/module.yaml:12-14`; `contracts/publication/hub_facility.json`, `hub_capacity.json`; `internal/platform/geo/port/wiring.go:24-25`; `app/wiring.go:70-72`; `cmd/api-platform/assembly/consumers.go:51-52` | Giữ (van có hợp đồng, MKG → lõi). Đích là lớp hình học chung của lõi (#319) với nguồn `mkg` |
| D-21 | `mkg.fieldops.collection_schedule.published/v1`, `mkg.fieldops.htx_collection_statement.published/v1` (`mkg/fieldops` → `pf/cropcycle` htx_collection_valve → `pf/notify`) | `internal/mkg/fieldops/module.yaml:22-26`; `contracts/publication/README.md` (bảng hợp đồng); `internal/platform/cropcycle/port/collection.go:24-25`; `app/collection.go:89-91`; `cmd/api-platform/assembly/consumers.go:53-54` | Gộp vào sổ song phương ở lõi (D-30). Hợp đồng nạp `collection_schedule`, `roll_count_statement` đã có ở `contracts/integration/ingest`. Bỏ van trùng |
| D-22 | `pf.cropcycle.collection_schedule.received/v1`, `pf.cropcycle.collection_statement.received/v1` (`pf/cropcycle` → `pf/notify`) | `internal/platform/cropcycle/module.yaml:16-18`; `internal/platform/notify/module.yaml:26-27` | Sự kiện của sổ song phương ở lõi. Mẫu thông báo do hệ HTX đăng ký (D-05) |
| D-23 | `mkg.measurement.mrv_collection_evidence.published/v1` (`mkg/measurement` → `pf/mrv`) | `internal/mkg/measurement/module.yaml:25,29`; `internal/platform/mrv/port/g3.go:20,32`; `app/g3.go:259`; `cmd/api-platform/assembly/consumers.go:64-65` | Giữ (van có hợp đồng). Chỉ đổi chủ bên nhận nếu người dùng xếp `pf/mrv` khác HTX |
| D-24 | `pf.cropcycle.coop_season_area.changed/v1` (`pf/cooperative` HTX → `pf/mechanization` CGH) | `internal/platform/cooperative/module.yaml:34`; `internal/platform/mechanization/module.yaml:24`; `cmd/api-platform/assembly/consumers.go:49-50` | Giữ dạng sự kiện. Đổi kiểu payload sang kiểu sinh từ `contracts/events` (D-03) |
| D-25 | Sự kiện HTX và lõi → `pf/metrics` layer_log (`season.*`, `plot.*`, `facility.recorded`, `balance.computed`, `network.published`) | `internal/platform/metrics/module.yaml:19-30`; `cmd/api-platform/assembly/consumers.go:66-67` | Giữ dạng sự kiện. Kiểu payload theo D-04 |
| D-26 | Sự kiện nội bộ MKG (`mkg.*` ở `contracts/events-internal`, vhost `mkg.internal`) | `contracts/publication/README.md` (đoạn "Sự kiện nội bộ MKG") | Giữ. Không rời vùng mkg |

### 2.4 Bề mặt HTTP giữa MKG và nền tảng

| Mã | Lời gọi (MKG → nền tảng) | Bên phục vụ | Dẫn nguồn | Hợp đồng thay thế |
|---|---|---|---|---|
| D-30 | `GET /v1/partner/htx-collection/responses` (phản hồi HTX về bảng kê) và đường song song `GET /v1/feeds/bilateral`, `/v1/feeds/{contract}/checksums` | `pf/cropcycle` (`pf_cropcycle.collection_response`, pf 000040) và sổ song phương `pf_coop.bilateral_record` (HTX) qua cổng tích hợp | `internal/mkg/fieldops/adapter/htxfeed.go:38`; `adapter/bilateral.go:173,221`; `internal/platform/cropcycle/handler/collection.go:23-24`; `app/collection.go:500-523`; `migrations/pf/000040_pf_cropcycle_htx_collection.up.sql:28,64,90,126`; `internal/platform/apiclient/ingest/staging.go:21`; `cmd/api-platform/assembly/partnerlegacy.go:54` | **Một** sổ song phương do **lõi** sở hữu (chuyển `bilateral_record` ra khỏi `pf_coop`, migration chỉ thêm, chép một lần có đếm). MKG ghi và đọc qua cổng tích hợp (khóa API). HTX ghi phản hồi qua API lõi. Gỡ van `pf/cropcycle` |
| D-31 | `GET /v1/partner/cooperatives/{ref}`, `/v1/partner/plots/{ref}`, `/v1/partner/season-harvest-dates` | `pf/party`, `pf/cooperative` (HTX) | `internal/mkg/fieldops/adapter/directory.go:163,181,208`; `internal/platform/party/handler/sharing.go:42-44`; `internal/platform/cooperative/plot/handler/http.go:27-28`; `season/handler/http.go:60` | Feed `cooperative_directory`, `plot_directory`, `season_harvest_dates` (đã có, `partnerlegacy.go:48-52`; MKG đã có nguồn feed `adapter/gatewayfeed.go:86`, `fieldops/port/directoryfeed.go:31`). Chuyển mặc định sang feed rồi gỡ `/v1/partner/*` (W5.10, điều kiện ở `partnerlegacy.go:21-29`) |
| D-32 | `GET/POST /v1/partner/waterway/route` | `pf/waterway` | `internal/mkg/logistics/adapter/waterway.go:127`; `internal/platform/waterway/handler/http.go:30-32`; `app/partner.go:26` | Feed `waterway_routes` (`partnerlegacy.go:53`), hoặc API tìm tuyến của lõi qua cổng tích hợp bằng khóa API |
| D-33 | `GET /v1/partner/grants` | `pf/party` | `cmd/api-platform/assembly/partnerlegacy.go:57`; `internal/platform/party/handler/sharing.go:42` | API cấp quyền của lõi qua cổng tích hợp (chưa có feed thay, `partnerlegacy.go:57` để trống) |

### 2.5 Route web (`web-internal`, `web-ops`)

| Mã | Màn hình | Phụ thuộc | Dẫn nguồn | Hợp đồng thay thế |
|---|---|---|---|---|
| D-35 | `web-internal` (MKG) | Chỉ gọi `api-internal`, không gọi API nền tảng. Issuer realm `agrigreen` | `apps/web-internal/src/config.ts:4,24-29` | Giữ. Audience riêng theo D-41 |
| D-36 | `web-ops` `/htx/thu-gom` (HTX) | Đọc lịch gom và bảng kê MKG, gửi phản hồi qua `/v1/cropcycle/htx-collection/*` (route của module MKG `pf/cropcycle`) | `apps/web-ops/src/app/htx/thu-gom/page.tsx:34,44,240`; `apps/web-ops/src/htx/collection.ts:53`; `internal/platform/cropcycle/handler/collection.go:17-20` | API của sổ song phương ở lõi (D-30). Màn hình thuộc hệ HTX |
| D-37 | `web-ops` `/quan-tri/kho-hub`, `/ban-do-gis` (lõi) | Hiện Hub MKG nhận qua van, chỉ cho nhập tay dung lượng | `apps/web-ops/src/app/quan-tri/kho-hub/page.tsx:46,166-233`; `apps/web-ops/src/app/ban-do-gis/page.tsx:543`; `internal/platform/geo/handler/g2.go:26-28` | Giữ (lớp GIS chung đọc dữ liệu MKG đã công bố) |
| D-38 | `web-ops` `/quan-tri/neo-htx` (lõi/HTX) | Người quản trị nền tảng chọn "MKG" làm bên lập HTX tạm, thay cho MKG tự gọi | `apps/web-ops/src/app/quan-tri/neo-htx/page.tsx:31,55,150,207-211` | MKG gọi API neo của lõi bằng tài khoản dịch vụ (#316, gói 4.5). Màn quản trị giữ cho trường hợp tay |
| D-39 | `web-ops` `/mo-phong` (SIM), `/cgh` (CGH), `/quan-tri/thuy-he` (SIM) | Nghiệp vụ MKG/CGH đang chạy trên web của nền tảng, client `agrigreen-web-ops` | `app/SIM/app.yaml:14-21`; `app/CGH/app.yaml:14-19`; `apps/web-ops/src/app/mo-phong/page.tsx`; `apps/web-ops/src/app/cgh/page.tsx` | Theo quyết định ở mục 5: chuyển `/mo-phong` sang `web-internal` cùng `pf/simulation` (gói 4.7). `/cgh` và thủy hệ chờ quyết |

### 2.6 App (`mkg-field-app`)

| Mã | Phụ thuộc | Dẫn nguồn | Hợp đồng thay thế |
|---|---|---|---|
| D-43 | Chỉ gọi `api-internal` (`/v1/fieldops/*`, `/v1/logistics/*`). Base mặc định `mkg-internal.dev.agrigreen.vn` | `apps/mkg-field-app/lib/main.dart:28-30`; `application/app_services.dart:28` | Giữ |
| D-44 | Dùng chung gói `agrigreen_mobile` với `htx-app` và `field-app`, kể cả issuer mặc định `…/realms/agrigreen` | `apps/mkg-field-app/pubspec.yaml:18-19`; `packages/agrigreen_mobile/lib/core/config.dart:65-66` | Giữ thư viện kỹ thuật dùng chung. Issuer và audience truyền theo từng app (`--dart-define`), không để mặc định chung khi HTX sang realm `htx` |

### 2.7 Vai và realm Keycloak

| Mã | Hiện trạng | Dẫn nguồn | Hợp đồng thay thế |
|---|---|---|---|
| D-40 | Vai đối tác của lõi mang tên MKG: `mkg_sync` là `RolePartnerSync`. Cropcycle khai lại hằng `RoleMKGSync`. Loại cấp quyền `htx_collection_responses` và port `ValveGrants` nằm trong lõi | `internal/platform/party/port/sharing.go:131,148,159,203,241,261`; `internal/platform/cropcycle/port/collection.go:20`; `internal/platform/party/module.yaml:72`; `internal/platform/cropcycle/module.yaml:24`; `deploy/compose/keycloak/agrigreen-realm.json:137` | MKG gọi như mọi đối tác bằng khóa API của cổng tích hợp (ADR-0033). Bỏ vai `mkg_sync` sau W5.10. Loại cấp quyền van chuyển theo D-30 |
| D-41 | Một realm `agrigreen` cho MKG (vai dòng 113-130, 137), HTX (`coop_manager`, `plot_editor`, `plot_viewer` dòng 83, 90, 91) và lõi (dòng 72-112). `api-platform` và `api-internal` chung `AG_OIDC_AUDIENCE=agrigreen-api` | `deploy/compose/keycloak/agrigreen-realm.json:2,72-137,429,465,490`; `deploy/compose/docker-compose.yml:43-48,321,358` | MKG ở lại realm `agrigreen` theo ADR (dòng 204), nhưng **audience riêng cho `api-internal`**: client `agrigreen-web-internal`, `agrigreen-mkg-field-app` gắn audience mới; `api-platform` không nhận token có audience này và ngược lại. HTX sang realm `htx` (NDC-HTX-IDENTITY) |
| D-42 | Tài khoản dịch vụ MKG lấy token từ realm `agrigreen` để gọi `/v1/partner/*` | `deploy/compose/docker-compose.yml:368-377` | Khóa API cổng tích hợp (đã có `adapter/gatewayfeed.go`, `adapter/bilateral.go`). Gỡ client `agrigreen-mkg-sync` sau W5.10 |

## 3. Lệch giữa ADR-0061 bổ sung 30/11 và mã

| Điểm trong ADR (dòng của bản kn-handoff) | Mã thực tế | Đề nghị sửa ADR |
|---|---|---|
| Dòng 197: "Module lõi đọc thẳng bảng HTX" ở 4 tệp | Bốn tệp chỉ nhắc `pf_coop` trong chú thích (D-14). Chỗ lõi đọc dữ liệu HTX thật là view `pf_geo_pub.v1_plot_*` (D-12). Phụ thuộc kiểu port là `CoopProfiles`, `BilateralLedger` | Thay danh sách 4 tệp bằng D-12, D-14. Phạm vi NDC-CORE-DECOUPLE gồm view `pf_geo_pub` và hai port trên |
| Dòng 192: `cropcycle` thuộc MKG | Đúng với mã (`cropcycle/module.go:1-4`). `app/HTX/app.yaml:9` còn ghi "mùa vụ, nhật ký, sản lượng" | Giữ. Sửa mô tả `app.yaml` ở gói 4.6 |
| Dòng 198: `mechanization`, `notify`, `metrics` import port HTX | Đúng, nhưng chỉ để lấy kiểu payload và hằng (D-03…D-06). Thêm `pf/reports` | Thêm `pf/reports`. Ghi rõ đây là phụ thuộc kiểu, thay bằng kiểu sinh từ `contracts/events` |
| Dòng 192, 204: MKG ở realm `agrigreen` | Đúng. Nhưng chung audience với `api-platform` (D-41) | Thêm yêu cầu audience riêng |
| Không nhắc | `pf/simulation`, `pf/waterway`, `pf/mrv`, `pf/mechanization` (app SIM, CGH) chưa xếp | Người dùng quyết ở mục 5 |

## 4. Gói tách đề xuất cho MKG

Chỉ là đề xuất, **chưa mở issue**. Cỡ: S ≤ 1 ngày, M 2–4 ngày, L ≥ 5 ngày. Gói nào đụng migration thì chỉ thêm mới, không DROP. Gói nào đụng view `_pub` thì chạy cả `./contracts/...`.

| # | Gói | Cỡ | Phụ thuộc | Phạm vi (mã D-xx) | Tiêu chí nghiệm thu |
|---|---|---|---|---|---|
| 4.1 | NDC-MKG-BOUNDARY-GATE | S | — | Cổng CI kiểu `tools/knboundary` cho MKG: chốt baseline mọi cạnh D-01…D-10, D-11…D-13, D-40 | Lệnh mới chạy trong CI. Baseline liệt kê đủ các cạnh của tài liệu này. Thêm một import `coopport` vào `pf/notify` thì CI đỏ. Baseline chỉ được giảm |
| 4.2 | NDC-MKG-EVENT-TYPES | M | 4.1 | D-03, D-04, D-06, D-24, D-25: kiểu payload sự kiện sinh từ `contracts/events`. Hằng vai sang `internal/shared/authz` | `go list` cho thấy `pf/metrics`, `pf/reports`, `pf/mechanization` không còn import `cooperative/port`, `cropcycle/port`, `mechanization/port` để lấy kiểu sự kiện hoặc vai. Test hợp đồng sự kiện xanh. Baseline 4.1 giảm |
| 4.3 | NDC-MKG-NOTIFY-REG | M | 4.2 | D-05, D-07, D-22: mẫu thông báo lịch gom và bảng kê (và mẫu HTX/CGH/MRV cùng mẫu đó) chuyển sang đăng ký qua `notify.Deps.Kinds/Builders/Renderers` của hệ chủ | `pf/notify` không import port domain nào ngoài lõi. Thông báo lịch gom và bảng kê vẫn đến quản lý HTX (test DB thật của consumer). Baseline 4.1 giảm |
| 4.4 | NDC-MKG-CROPCYCLE-PUB | M | — (nên sau #317) | D-11, D-12, D-13: HTX công bố view sự kiện vụ, sản lượng, thửa trong `pf_cooperative_pub` (migration chỉ thêm, khai `contracts/pubview`). `pf/metrics` đổi nguồn. View `pf_cropcycle_pub.v1_*`, `pf_geo_pub.v1_plot_*` ghi ngừng dùng | Số đếm hợp đồng ở `contracts/pubview/pubview_test.go` cập nhật. Chỉ số metrics trước và sau đổi nguồn khớp trên cùng dữ liệu (test DB thật). Không còn bên đọc mới của view cũ |
| 4.5 | NDC-MKG-ANCHOR-CLIENT | S | #316 | D-16, D-38: MKG lập HTX tạm qua API neo của lõi bằng tài khoản dịch vụ, `created_by_kind = mkg` | Test DB thật: MKG tạo neo tạm. Trùng MST trả 409 kèm `existing_anchor_id`. Không còn đường MKG ghi neo qua màn quản trị nền tảng, trừ thao tác tay có nhật ký |
| 4.6 | NDC-MKG-VALVE-BILATERAL | L | 4.3, 4.4, NDC-CORE-DECOUPLE | D-01, D-02, D-21, D-30, D-36: sổ song phương ra lõi (chép một lần từ `pf_coop.bilateral_record`, có đếm). Van `collection_*` và bảng pf 000040 thôi nhận ghi mới (giữ đọc). `/htx/thu-gom` đọc API sổ song phương. `collection_volume` tính ở lõi. Gỡ module `pf/cropcycle` khỏi `app/*.yaml`, sửa `app/HTX/app.yaml:9` | Một đường duy nhất cho lịch gom, bảng kê, phản hồi. Số bản ghi trước và sau chép khớp. Test DB thật luồng MKG ghi → HTX phản hồi → MKG đọc. `/v1/partner/htx-collection/responses` trả 410 hoặc chuyển hướng theo `partnerlegacy`. Baseline 4.1 giảm D-01, D-02 |
| 4.7 | NDC-MKG-SIM-MOVE | L | 4.8; người dùng chốt mục 5 | D-09, D-39: `pf/simulation` sang vùng mkg (`internal/mkg/hubsim`, cụm mkg, `api-internal`, màn `/mo-phong` sang `web-internal`). Nguồn cung qua feed. Tuyến qua `waterway_routes`. Hub từ `mkg/hub` | archlint R-03 xanh. `cmd/api-platform/assembly/wiring.go` không còn `SupplySource`, `WaterwayRouter`. Kết quả mô phỏng trên ảnh chụp cố định khớp trước và sau. Dữ liệu `pf_simulation` chép sang cụm mkg có đếm |
| 4.8 | NDC-MKG-FEEDS-CUTOVER | M | ký hợp đồng cổng tích hợp (A7, `contracts/integration/README.md`) | D-31, D-32, D-33, D-40, D-42: `mkg/fieldops` mặc định đọc feed danh bạ, `mkg/logistics` đọc `waterway_routes`. Khi metric `ag_partner_legacy_calls_total` bằng 0 trong 14 ngày thì gỡ `/v1/partner/*`, vai `mkg_sync`, client `agrigreen-mkg-sync` | Đối soát `fieldops.directory_source_compare` khớp. Metric bằng 0 đủ 14 ngày. Route `/v1/partner/*` gỡ. Realm không còn `mkg_sync`. Test DB thật của MKG đọc feed |
| 4.9 | NDC-MKG-AUDIENCE | M | NDC-HTX-IDENTITY (tránh sửa realm chồng nhau) | D-44, D-41: audience riêng cho `api-internal`. Hai client MKG gắn audience đó. `api-platform` từ chối token MKG. `mkg-field-app` truyền issuer và audience riêng | Test: token của `agrigreen-web-internal` gọi `api-platform` trả 401, gọi `api-internal` trả 200. Ngược lại với token `agrigreen-web-ops`. `realm.json` và compose cập nhật. Không đổi `sub` người dùng |

Thứ tự gợi ý: 4.1 → 4.2 → 4.3 và 4.4 (song song) → 4.5 (khi #316 gộp) → 4.6 → 4.8 → 4.7. Gói 4.9 làm sau NDC-HTX-IDENTITY.

## 5. Câu hỏi mở cho người dùng

Báo cáo không tự chốt ba điểm sau. Bảng mục 1 ghi "chờ quyết" cho các module liên quan.

1. **`pf/mechanization` (app CGH, khách hàng Cục KTHT):** xếp vào hệ MKG, hay coi là hệ thứ tư ngang KN/HTX/MKG? Tạm xếp MKG vì đây là sản phẩm khách hàng do Mekong Green vận hành, không phải dữ liệu HTX tự khai.
2. **`pf/simulation` và `pf/waterway`:** đề xuất chuyển simulation sang MKG (gói 4.7) và giữ waterway ở lõi như lớp tham chiếu GIS. Nếu người dùng muốn giữ cả app SIM trên nền tảng thì bỏ gói 4.7, và D-09 xử lý bằng feed ngay trong vùng `pf`.
3. **`pf/mrv`:** tạm xếp HTX vì hồ sơ MRV đi theo vụ và nhật ký HTX (`app/HTX/app.yaml:14`). Nếu chương trình carbon là của MKG thì `pf/mrv` sang MKG. Van `mrv_collection_evidence` (D-23) khi đó thành sự kiện nội bộ MKG.

## 6. Người dùng đã quyết (30/11/2026)

1. **`pf/mechanization` (CGH) là hệ thứ tư riêng**, ngang KN/HTX/MKG: nhóm người dùng và ranh giới riêng, chỉ trao đổi với HTX/MKG qua lõi. Mục 1 sửa "chờ quyết" thành "hệ CGH".
2. **`pf/simulation` sang MKG, `pf/waterway` ở lõi** (theo đề xuất): giữ gói 4.7 NDC-MKG-SIM-MOVE.
3. **`pf/mrv` là module của nền tảng dùng chung (lõi)**, không thuộc HTX hay MKG: các hệ đẩy bằng chứng xuống MRV qua hợp đồng; van `mrv_collection_evidence` (D-23) là hợp đồng lõi ↔ MKG.

Hệ quả cho gói: thêm gói NDC-CGH-BOUNDARY (tách CGH thành hệ riêng: phụ thuộc port HTX của `pf/mechanization` chuyển sang hợp đồng, realm/vai riêng) — đề xuất cỡ M, phụ thuộc 4.2 NDC-MKG-EVENT-TYPES.

