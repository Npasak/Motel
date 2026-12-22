package his

import (
	"testing"
	"time"
)

func TestSplitThaiTitle(t *testing.T) {
	cases := []struct {
		in         string
		wantPrefix string
		wantName   string
	}{
		{"นายสมชาย ใจดี", "นาย", "สมชาย ใจดี"},
		{"พระครูสุจิตตานุรักษ์ ใจดี", "พระครู", "สุจิตตานุรักษ์ ใจดี"},
		{"พระสมชาย วัดป่า", "พระ", "สมชาย วัดป่า"},
		{"สามเณรต้น กล้า", "สามเณร", "ต้น กล้า"},
		{"สมชาย ใจดี", "", "สมชาย ใจดี"},
	}

	for _, tc := range cases {
		p, n := SplitThaiTitle(tc.in)
		if p != tc.wantPrefix || n != tc.wantName {
			t.Errorf("SplitThaiTitle(%q) = (%q, %q), want (%q, %q)", tc.in, p, n, tc.wantPrefix, tc.wantName)
		}
	}
}

func TestCalculateAge(t *testing.T) {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.Local)
	y, m, txt := CalculateAge("1983-11-02", now)
	if y != 43 || m != 1 || txt != "43 ปี 1 เดือน" {
		t.Fatalf("CalculateAge = (%d, %d, %q), want (43, 1, '43 ปี 1 เดือน')", y, m, txt)
	}
}

func TestIsLoginSuccessBodyWithBOM(t *testing.T) {
	bomUser := append([]byte{0xEF, 0xBB, 0xBF}, []byte("user\r\n")...)
	if !isLoginSuccessBody(bomUser) {
		t.Fatalf("expected BOM-prefixed 'user' to be recognized as login success")
	}
	if !isLoginSuccessBody([]byte("admin")) {
		t.Fatalf("expected 'admin' to be recognized as login success")
	}
	if isLoginSuccessBody([]byte("0")) {
		t.Fatalf("expected '0' to fail login check")
	}
}
