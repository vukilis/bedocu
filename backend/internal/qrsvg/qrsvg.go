// Package qrsvg renders a QR code as a small SVG (one path, no scripts), for
// the TOTP enrolment key and the QR sign-in link. The client shows it as a
// data: URL image, so no frontend QR library is needed (decided 2026-12-17).
package qrsvg

import (
	"fmt"
	"strings"

	"rsc.io/qr"
)

// quiet is the white border in modules (the QR spec asks for 4).
const quiet = 4

// Encode renders text as an SVG QR code at error correction level M.
func Encode(text string) (string, error) {
	c, err := qr.Encode(text, qr.M)
	if err != nil {
		return "", fmt.Errorf("qr encode: %w", err)
	}
	n := c.Size + 2*quiet
	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" shape-rendering="crispEdges">`, n, n)
	fmt.Fprintf(&b, `<rect width="%d" height="%d" fill="#fff"/><path fill="#000" d="`, n, n)
	for y := range c.Size {
		for x := 0; x < c.Size; {
			if !c.Black(x, y) {
				x++
				continue
			}
			start := x
			for x < c.Size && c.Black(x, y) {
				x++
			}
			fmt.Fprintf(&b, "M%d %dh%dv1h-%dz", start+quiet, y+quiet, x-start, x-start)
		}
	}
	b.WriteString(`"/></svg>`)
	return b.String(), nil
}
