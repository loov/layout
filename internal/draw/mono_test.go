package draw

import "testing"

// TestMonoLineWidth measures monospaced text by its columns, so that
// narrow characters take as much room as the rest
func TestMonoLineWidth(t *testing.T) {
	for font, want := range map[string]bool{"monospace": true, "Courier New": true, "DejaVu Sans Mono": true, "Times-Roman": false, "": false} {
		if IsMonospace(font) != want {
			t.Errorf("IsMonospace(%q) = %v", font, !want)
		}
	}
	if w := MonoLineWidth("Net-(U3-D1)", 10); w != 66 {
		t.Errorf("MonoLineWidth = %v, want 66", w)
	}
}
