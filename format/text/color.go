package text

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/loov/layout"
)

// rgb packs a color for a cell: 0 is the terminal default, anything else
// is 1<<24 | red<<16 | green<<8 | blue. Transparent colors are the default.
func rgb(color layout.Color) uint32 {
	if color == nil {
		return 0
	}
	r, g, b, a := color.RGBA8()
	if a == 0 {
		return 0
	}
	return 1<<24 | uint32(r)<<16 | uint32(g)<<8 | uint32(b)
}

// black and white packed by rgb
const (
	blackRGB = 1 << 24
	whiteRGB = 1<<24 | 0xFFFFFF
)

// the escape code parameters that reset the colors to the terminal's,
// and the basic colors that stand out on a light or dark fill
const (
	resetFg     = "39"
	resetBg     = "49"
	ansiBlack   = 30
	ansiBrWhite = 97
)

// channels returns the red, green and blue of a color packed by rgb
func channels(color uint32) (r, g, b uint32) {
	return color >> 16 & 0xFF, color >> 8 & 0xFF, color & 0xFF
}

// Options configure WriteColor and WriteOptions.
type Options struct {
	// Palette selects how colors are written.
	Palette Palette
	// Background fills the whole drawing; nil takes the graph's, see
	// layout.Graph.Background, and leaves it to the terminal without one.
	Background layout.Color
	// NoLegacyGlyphs draws diamonds without the diagonals of Symbols for
	// Legacy Computing, such as 🯐, which fewer fonts have, with ╱, ╲, ▁
	// and ▔ in their place: larger, and with their points on the corners
	// of cells.
	NoLegacyGlyphs bool
}

// Palette selects the colors that WriteColor writes.
type Palette int

const (
	// ANSI16 maps colors to the 16 basic ANSI colors, which terminals draw
	// from their theme, so that the drawing fits light and dark themes.
	// Grays and washed out fills are left to the terminal.
	ANSI16 Palette = iota
	// TrueColor writes colors as given, with 24-bit escape codes.
	TrueColor
)

// codes returns the escape code parameters that select the cell colors
// fg and bg. Lines and text without a color are black or white on a fill
// or background, whichever stands out.
func (opts *Options) codes(fg, bg uint32) (string, string) {
	if opts.Palette == TrueColor {
		code := func(set int, color uint32) string {
			r, g, b := channels(color)
			return fmt.Sprintf("%d;2;%d;%d;%d", set, r, g, b)
		}
		if bg == 0 {
			bg = rgb(opts.Background)
		}
		f, b := resetFg, resetBg
		if bg != 0 {
			b = code(48, bg)
			if fg == 0 && lightness(bg) >= 0.5 {
				fg = blackRGB
			} else if fg == 0 {
				fg = whiteRGB
			}
		}
		if fg != 0 {
			f = code(38, fg)
		}
		return f, b
	}
	under := bg
	b := ansi16(bg, fill)
	if b == 0 {
		under = rgb(opts.Background)
		b = ansi16(under, ground)
	}
	f := ansi16(fg, ink)
	if b != 0 {
		f = ansi16(fg, inkOnFill)
		if f == 0 && lightness(under) >= 0.5 {
			f = ansiBlack
		} else if f == 0 {
			f = ansiBrWhite
		}
	}
	code := func(n int, reset string) string {
		if n == 0 {
			return reset
		}
		return strconv.Itoa(n)
	}

	return code(f, resetFg), code(b, resetBg)
}

// role is what a color is used for when mapping it to the basic colors
type role int

const (
	ink       role = iota // lines and text on the terminal background
	inkOnFill             // lines and text on a fill or background
	fill                  // inside nodes and clusters
	ground                // the background of the whole drawing
)

// ansi16 returns the escape code of the basic ANSI color closest to color
// in its role, or 0 for the terminal default. Themes change the shades
// but keep the hues, so the hue picks the color and lightness picks
// between normal and bright. Grays on the terminal background become the
// default or bright black, which themes keep readable, and dark or light
// ones on a fill become black or bright white. Gray and washed out fills
// are dropped; a gray background picks the closest gray.
func ansi16(color uint32, role role) int {
	if color == 0 {
		return 0
	}
	r8, g8, b8 := channels(color)
	r, g, b := float64(r8)/0xFF, float64(g8)/0xFF, float64(b8)/0xFF
	hi, lo := max(r, g, b), min(r, g, b)
	light := (hi + lo) / 2
	base := 30
	if role >= fill {
		base = 40
	}
	if hi-lo < 0.15 || role == fill && light > 0.85 {
		switch {
		case role == fill:
			return 0
		case role == ground:
			return base + [4]int{0, 60, 7, 67}[min(int(light*4), 3)]
		case role == inkOnFill && light < 0.3:
			return ansiBlack
		case role == inkOnFill && light >= 0.7:
			return ansiBrWhite
		case light < 0.3 || light >= 0.7:
			return 0
		}

		return 90
	}
	var hue float64 // in sixths of the circle: red, yellow, green, cyan, blue, magenta
	switch hi {
	case r:
		hue = math.Mod((g-b)/(hi-lo)+6, 6)
	case g:
		hue = (b-r)/(hi-lo) + 2
	default:
		hue = (r-g)/(hi-lo) + 4
	}

	if light > 0.6 {
		base += 60
	}
	return base + [6]int{1, 3, 2, 6, 4, 5}[int(hue+0.5)%6]
}

// lightness returns the HSL lightness of a cell color, in [0, 1]
func lightness(color uint32) float64 {
	r, g, b := channels(color)
	return float64(max(r, g, b)+min(r, g, b)) / (2 * 0xFF)
}

// encode writes the grid as lines of text without trailing blanks,
// colored with escape codes unless opts is nil; the colors of the cells
// index palette
func encode(g grid, palette []uint32, opts *Options) string {
	// the escape code parameters of each pair of cell colors
	codes := map[[2]uint32][2]string{}
	code := func(x cell) (string, string) {
		if opts == nil {
			return resetFg, resetBg
		}
		k := [2]uint32{palette[x.fg], palette[x.bg]}
		fb, ok := codes[k]
		if !ok {
			fb[0], fb[1] = opts.codes(k[0], k[1])
			codes[k] = fb
		}
		return fb[0], fb[1]
	}

	var out strings.Builder
	for _, line := range g {
		end := 0
		for i, x := range line {
			if _, bg := code(x); x.r != ' ' || bg != resetBg {
				end = i + 1
			}
		}
		f, b := resetFg, resetBg
		st := uint8(0)
		for _, x := range line[:end] {
			want, bg := code(x)
			style := x.style &^ pinned
			if opts == nil {
				style = 0
			}
			// blanks show only the background
			if x.r == ' ' && style&(underline|strike) == 0 {
				want = f
				style = st
			}
			if want != f || bg != b || style != st {
				var codes strings.Builder
				if style != st {
					// off, then on, as bold and dim share an off
					codes.WriteString("22;23;24;29;")
					for _, on := range []struct {
						bit  uint8
						code string
					}{{bold, "1;"}, {italic, "3;"}, {underline, "4;"}, {strike, "9;"}} {
						if style&on.bit != 0 {
							codes.WriteString(on.code)
						}
					}
				}
				f, b = want, bg
				st = style
				out.WriteString("\x1b[" + codes.String() + f + ";" + b + "m")
			}
			if x.r != covered {
				out.WriteRune(x.r)
				out.WriteString(x.marks)
			}
		}

		if f != resetFg || b != resetBg || st != 0 {
			out.WriteString("\x1b[0m")
		}
		out.WriteByte('\n')
	}

	return out.String()
}
