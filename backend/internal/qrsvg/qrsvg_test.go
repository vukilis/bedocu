package qrsvg

import (
	"strings"
	"testing"
)

func TestEncode(t *testing.T) {
	for _, in := range []string{"otpauth://totp/bedocu:ana?secret=JBSWY3DPEHPK3PXP&issuer=bedocu", "https://docs.example.com/qr/abc"} {
		svg, err := Encode(in)
		if err != nil {
			t.Fatalf("Encode(%q): %v", in, err)
		}
		if !strings.HasPrefix(svg, "<svg ") || !strings.HasSuffix(svg, "</svg>") || !strings.Contains(svg, "M4 4h7") {
			t.Fatalf("unexpected svg: %.120s", svg)
		}
		if strings.Contains(svg, "<script") {
			t.Fatal("svg must not contain scripts")
		}
	}
}
