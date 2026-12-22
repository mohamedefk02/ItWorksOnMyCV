package runner

import "testing"

func TestParseWarnings(t *testing.T) {
	sample := `Overfull \hbox (12.34pt too wide) in paragraph at lines 42--45
Overfull \vbox (4.0pt too high) has occurred while \output is active
Missing character: There is no ✗ in font cmr10!
LaTeX Warning: File ` + "`photo.png'" + ` not found on input line 10.
Undefined control sequence.`

	ws := ParseWarnings(sample)
	if len(ws) != 5 {
		t.Fatalf("expected 5 warnings, got %d: %+v", len(ws), ws)
	}
	if ws[0].Type != "overfull_hbox" || ws[0].Line != 42 {
		t.Fatalf("unexpected first warning: %+v", ws[0])
	}
	if ws[3].Type != "missing_asset" {
		t.Fatalf("expected missing_asset, got: %+v", ws[3])
	}
}
