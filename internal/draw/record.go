package draw

import (
	"slices"
	"strings"
)

// Record is a field of a record shaped node: either text or a row/column
// of sub-fields. The bounds X0, Y0 to X1, Y1 are relative to the node's
// top left corner and filled in by LayoutRecord.
type Record struct {
	Text     string
	Port     string // the name in the <port> the field starts with
	Fields   []*Record
	Vertical bool // sub-fields are stacked top to bottom

	X0, Y0, X1, Y1 float64
}

// Leaf reports whether the field has no sub-fields.
func (rec *Record) Leaf() bool { return len(rec.Fields) == 0 }

// Width returns the width of the field's box.
func (rec *Record) Width() float64 { return rec.X1 - rec.X0 }

// Center returns the center of the field's box.
func (rec *Record) Center() (x, y float64) { return (rec.X0 + rec.X1) / 2, (rec.Y0 + rec.Y1) / 2 }

// ParseRecord parses a record label such as "a|{b|c}|<p> d": fields are
// separated by |, braces flip the stacking direction, <port> prefixes are
// dropped and \l \r \n line breaks become newlines. The fields stack top
// to bottom when vertical is set, as they do in graphs laid out sideways.
func ParseRecord(label string, vertical bool) *Record {
	rec, _ := parseRecord(label, vertical)
	return rec
}

func parseRecord(s string, vertical bool) (*Record, string) {
	rec := &Record{Vertical: vertical}
	var text strings.Builder
	literal := false // the field starts with an escaped angle bracket
	grouped := false // the pending field is a brace group, not text
	flush := func() {
		if !grouped {
			port, field := cleanRecordText(text.String(), literal)
			rec.Fields = append(rec.Fields, &Record{Text: field, Port: port})
		}
		text.Reset()
		literal = false
		grouped = false
	}

	for len(s) > 0 {
		c := s[0]
		switch {
		case c == '\\' && len(s) > 1:
			if s[1] == '<' && strings.TrimSpace(text.String()) == "" {
				literal = true
			}
			switch s[1] {
			case 'l':
				text.WriteString(LeftMark + "\n")
			case 'r':
				text.WriteString(RightMark + "\n")
			case 'n':
				text.WriteByte('\n')
			default:
				text.WriteByte(s[1])
			}
			s = s[2:]
			continue
		case c == '|':
			flush()
		case c == '{':
			sub, rest := parseRecord(s[1:], !vertical)
			// a brace group replaces the pending text field
			if port, body := cleanRecordText(text.String(), literal); port != "" && body == "" {
				sub.Port = port
				text.Reset()
			} else if strings.TrimSpace(text.String()) != "" {
				flush()
			} else {
				text.Reset()
			}
			rec.Fields = append(rec.Fields, sub)
			grouped = true
			s = rest
			// text after a group before the next | is ignored
			for len(s) > 0 && s[0] != '|' && s[0] != '}' {
				s = s[1:]
			}
			continue
		case c == '}':
			flush()
			return rec, s[1:]
		default:
			text.WriteByte(c)
		}

		s = s[1:]
	}

	flush()
	return rec, ""
}

// cleanRecordText splits the name of a <port> prefix off the text of a
// field; parseRecord already turned escapes into the characters they
// stand for
func cleanRecordText(s string, literal bool) (port, text string) {
	s = strings.TrimSpace(s)
	if !literal && strings.HasPrefix(s, "<") {
		if end := strings.Index(s, ">"); end >= 0 {
			return strings.TrimSpace(s[1:end]), strings.TrimSpace(s[end+1:])
		}
	}
	return "", s
}

// PortNames returns the declared ports in record order.
func (rec *Record) PortNames() []string {
	var names []string
	var collect func(*Record)
	collect = func(r *Record) {
		if r.Port != "" {
			names = append(names, r.Port)
		}
		for _, f := range r.Fields {
			collect(f)
		}
	}
	collect(rec)
	return names
}

// Field returns the field of rec whose port is named port, or nil
func (rec *Record) Field(port string) *Record {
	if rec.Port == port {
		return rec
	}
	for _, field := range rec.Fields {
		if f := field.Field(port); f != nil {
			return f
		}
	}
	return nil
}

// Turn is how a node is turned: clockwise by its low two bits of quarter
// turns, after mirroring left to right when TurnMirrored is set. The
// encoding is that of layout.Orientation.
type Turn uint8

// TurnMirrored is the bit of a Turn that mirrors left to right.
const TurnMirrored Turn = 4

// Axes returns where the x and the y axis of a turned node point in the
// drawing, as steps of one along x or y.
func (t Turn) Axes() (x, y [2]int) {
	x, y = [2]int{1, 0}, [2]int{0, 1}
	if t&TurnMirrored != 0 {
		x[0] = -1
	}
	for range t & 3 {
		// a quarter turn clockwise, with y down
		x, y = [2]int{-x[1], x[0]}, [2]int{-y[1], y[0]}
	}
	return x, y
}

// Turn restacks the fields of rec as the record turned by t is drawn:
// each row or column of fields runs along where its axis points, the
// other way round when it points left or up. The text in the fields
// stays upright.
func (rec *Record) Turn(t Turn) *Record {
	if t == 0 {
		return rec
	}
	ax, ay := t.Axes()
	var walk func(r *Record)
	walk = func(r *Record) {
		if r.Leaf() {
			return
		}
		d := ax
		if r.Vertical {
			d = ay
		}
		r.Vertical = d[1] != 0
		if d[0]+d[1] < 0 {
			slices.Reverse(r.Fields)
		}
		for _, f := range r.Fields {
			walk(f)
		}
	}
	walk(rec)
	return rec
}

// LayoutRecord parses a record label, see ParseRecord, turned by turn,
// and computes the field boxes for a node of the given size. Fields get
// their natural size, with any extra room shared equally. The text is
// measured as by TextSize.
func LayoutRecord(label string, vertical bool, turn Turn, width, height, lineHeight, fontSize float64, lineWidth func(line string) float64) *Record {
	rec := ParseRecord(label, vertical).Turn(turn)
	measureRecord(rec, lineHeight, fontSize, lineWidth)
	placeRecord(rec, 0, 0, width, height)
	return rec
}

// RecordSize returns the natural size of a record label turned by turn,
// measuring the text as by TextSize.
func RecordSize(label string, vertical bool, turn Turn, lineHeight, fontSize float64, lineWidth func(line string) float64) (w, h float64) {
	return measureRecord(ParseRecord(label, vertical).Turn(turn), lineHeight, fontSize, lineWidth)
}

// measureRecord computes the natural size of each field, storing it in
// X1, Y1 (relative to a zero X0, Y0), and returns the total.
func measureRecord(rec *Record, lineHeight, fontSize float64, lineWidth func(line string) float64) (w, h float64) {
	pad := fontSize * 0.5
	if rec.Leaf() {
		w, h := TextSize(rec.Text, lineHeight, fontSize, lineWidth)
		rec.X1, rec.Y1 = w+2*pad, h+pad
		return rec.X1, rec.Y1
	}
	for _, field := range rec.Fields {
		fw, fh := measureRecord(field, lineHeight, fontSize, lineWidth)
		if rec.Vertical {
			w, h = max(w, fw), h+fh
		} else {
			w, h = w+fw, max(h, fh)
		}
	}

	rec.X1, rec.Y1 = w, h
	return w, h
}

// placeRecord assigns final boxes, stretching fields to fill the size
func placeRecord(rec *Record, x, y, width, height float64) {
	rec.X0, rec.Y0 = x, y
	rec.X1, rec.Y1 = x+width, y+height
	if rec.Leaf() {
		return
	}
	var natural float64
	for _, field := range rec.Fields {
		if rec.Vertical {
			natural += field.Y1
		} else {
			natural += field.X1
		}
	}

	for _, field := range rec.Fields {
		if rec.Vertical {
			h := field.Y1 + (height-natural)/float64(len(rec.Fields))
			placeRecord(field, x, y, width, h)
			y += h
		} else {
			w := field.X1 + (width-natural)/float64(len(rec.Fields))
			placeRecord(field, x, y, w, height)
			x += w
		}
	}
}
