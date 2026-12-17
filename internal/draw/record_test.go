package draw

import (
	"strings"
	"testing"
)

// TestRecordTurn restacks the fields of a turned record as drawn, with
// the text upright
func TestRecordTurn(t *testing.T) {
	// fields in drawing order: rows left to right, columns top to bottom
	show := func(rec *Record) string {
		var walk func(r *Record) string
		walk = func(r *Record) string {
			if r.Leaf() {
				return r.Text
			}
			var parts []string
			for _, f := range r.Fields {
				parts = append(parts, walk(f))
			}
			if r.Vertical {
				return "(" + strings.Join(parts, "/") + ")"
			}
			return "[" + strings.Join(parts, " ") + "]"
		}
		return walk(rec)
	}

	for _, tc := range []struct {
		turn Turn
		want string
	}{
		{0, "[a (b/c) d]"},
		{1, "(a/[c b]/d)"},
		{2, "[d (c/b) a]"},
		{3, "(d/[b c]/a)"},
		{TurnMirrored, "[d (b/c) a]"},
		{TurnMirrored | 1, "(d/[c b]/a)"},
	} {
		got := show(ParseRecord("a|{b|c}|d", false).Turn(tc.turn))
		if got != tc.want {
			t.Errorf("turn %d: %s, want %s", tc.turn, got, tc.want)
		}
	}

	// a quarter turn makes a row tall: its size is the column's
	w0, h0 := RecordSize("a|b|c", false, 0, 16, 14, nil)
	w1, h1 := RecordSize("a|b|c", false, 1, 16, 14, nil)
	if w1 >= w0 || h1 <= h0 {
		t.Errorf("upright %vx%v, turned %vx%v", w0, h0, w1, h1)
	}
}

func TestParseRecord(t *testing.T) {
	rec := ParseRecord("<f0> left|<f1> mid\\nline|{top|bottom}", false)
	if len(rec.Fields) != 3 || rec.Vertical {
		t.Fatalf("expected 3 horizontal fields, got %+v", rec)
	}
	if rec.Fields[0].Text != "left" || rec.Fields[1].Text != "mid\nline" {
		t.Errorf("text fields wrong: %q %q", rec.Fields[0].Text, rec.Fields[1].Text)
	}
	group := rec.Fields[2]
	if !group.Vertical || len(group.Fields) != 2 || group.Fields[1].Text != "bottom" {
		t.Errorf("group wrong: %+v", group)
	}
}

// TestParseRecordEscapedBackslash checks that an escaped backslash stays
// a backslash rather than starting a line break with the next letter.
func TestParseRecordEscapedBackslash(t *testing.T) {
	rec := ParseRecord(`C:\\new|x`, false)
	if len(rec.Fields) != 2 || rec.Fields[0].Text != `C:\new` {
		t.Errorf("got %+v, want C:\\new first", rec.Fields[0])
	}
}

// TestTableRecordPorts checks that cells without a border between them
// share a field, unless the lower one names a port, which a field can
// only have at its start.
func TestTableRecordPorts(t *testing.T) {
	label := `<<table cellborder="1"><tr><td port="a" sides="ltr">one</td></tr><tr><td sides="lbr">two</td></tr><tr><td port="c" sides="ltr">three</td></tr><tr><td port="d" sides="lbr">four</td></tr></table>>`
	got, ok := TableRecord(label, true)
	if want := "<a>one\ntwo|<c>three|<d>four"; !ok || got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// TestTableRecordPortCase checks that port names keep their case, as
// Graphviz compares them case-sensitively.
func TestTableRecordPortCase(t *testing.T) {
	label := `<<table cellborder="1"><tr><td port="InPort">one</td><td port="OUT">two</td></tr></table>>`
	got, ok := TableRecord(label, true)
	if want := "{<InPort>one|<OUT>two}"; !ok || got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNestedTableFields(t *testing.T) {
	label := `<<TABLE><TR><TD SIDES="T" PORT="x">x</TD></TR><TR><TD PORT="outer"><TABLE><TR><TD>&lt;n&gt;Y</TD></TR></TABLE></TD></TR></TABLE>>`
	rec, ok := TableRecord(label, true)
	if !ok {
		t.Fatal("missing table")
	}
	r := ParseRecord(rec, true)
	if r.Field("outer") == nil || r.Field("x") == nil || r.Field("n") != nil {
		t.Fatalf("ports %q in %q", r.PortNames(), rec)
	}
	if got := r.Field("outer").Fields[0].Text; got != "<n>Y" {
		t.Errorf("cell text %q", got)
	}
}
