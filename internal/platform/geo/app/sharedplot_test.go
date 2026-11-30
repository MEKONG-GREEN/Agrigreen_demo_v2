package app

import (
	"strings"
	"testing"
)

// Diện tích khai báo của bề mặt nhập thửa dùng chung (#319): cú pháp thập phân thường kiểm trước khi parse.
func TestDeclaredArea(t *testing.T) {
	for _, ok := range []string{"1", "1.2", "0.0001", "999.9999", "1000", " 12.5 "} {
		if _, bad := declaredArea(ok); bad != "" {
			t.Errorf("%q phải hợp lệ: %s", ok, bad)
		}
	}
	for _, no := range []string{"", "0", "0.0000", "-1", "1000.0001", "1e100000", "1e-100000", "1,5", "1.23456", ".5", "5.",
		"NaN", "Infinity", "0x10", strings.Repeat("9", 100000), "1." + strings.Repeat("0", 100000)} {
		if d, bad := declaredArea(no); bad == "" || !d.IsZero() {
			t.Errorf("%.20q phải bị từ chối (nhận %s)", no, d)
		}
	}
}
