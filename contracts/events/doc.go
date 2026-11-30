// Package events là kiểu payload và tên sự kiện nền tảng sinh từ schema contracts/events/<type>.v<N>.json
// (tools/eventgen, gói NDC-MKG-EVENT-TYPES #326). Bên tiêu thụ ở hệ khác giải payload bằng kiểu ở đây thay vì
// import port của module phát (báo cáo #324 docs/kn/tach-he-thong/mkg-ranh-gioi-2026-11.md, D-03, D-04, D-24,
// D-25). Struct payload của bên phát vẫn ở port/ của module chủ, có //ag:event, contractcheck so với cùng schema.
//
// Không sửa events_gen.go bằng tay: đổi schema rồi chạy go run ./tools/eventgen.
package events
