package edit

import (
	"strings"
	"testing"

	"github.com/go-slides/slides/deck"
)

// BenchmarkPlanResize: one gesture on a 100-slide deck, parsed once. Read the
// allocs/op; the times depend on the machine's load.
func BenchmarkPlanResize(b *testing.B) {
	var sb strings.Builder
	for i := 0; i < 100; i++ {
		sb.WriteString("# Slide\n\ntext\n\n![A picture w:10](a.png)\n\n---\n\n")
	}
	src := sb.String()
	d, err := deck.Parse([]byte(src), deck.Options{SpanMap: true})
	if err != nil {
		b.Fatal(err)
	}
	op := Resize{Image: "s50.b2.i0", Width: &Dim{Value: 300}}
	if _, err := Plan(src, d, op); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := Plan(src, d, op); err != nil {
			b.Fatal(err)
		}
	}
}
