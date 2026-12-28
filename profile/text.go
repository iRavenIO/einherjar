package profile

import (
	"bytes"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

var keyForm = regexp.MustCompile(`odk_[A-Za-z0-9]{8}[A-Za-z0-9_-]*`)

func invalidUTF8(data []byte) int {
	for at := 0; at < len(data); {
		r, size := utf8.DecodeRune(data[at:])
		if r == utf8.RuneError && size == 1 {
			return at
		}
		at += size
	}
	return -1
}

// checkInstructions returns every fault of the text, at most one of each code for a line.
func checkInstructions(data []byte, bound int) []*Fault {
	fault := func(line int, code, message string) *Fault {
		return &Fault{Code: code, File: InstructionsFile, Line: line, Message: message}
	}
	if len(data) > bound {
		return []*Fault{fault(1+bytes.Count(data[:bound], []byte("\n")), CodeTooLong,
			fmt.Sprintf("the text is over %d bytes", bound))}
	}
	if at := invalidUTF8(data); at >= 0 {
		return []*Fault{fault(1+bytes.Count(data[:at], []byte("\n")), CodeNotUTF8, "the text is not UTF-8")}
	}
	text := string(data)
	var faults []*Fault
	for i, line := range strings.Split(text, "\n") {
		faults = append(faults, checkCharacters([]rune(line), i+1)...)
	}
	faults = append(faults, checkBlocks(text)...)
	slices.SortStableFunc(faults, func(a, b *Fault) int { return a.Line - b.Line })
	for _, f := range faults {
		f.File = InstructionsFile
	}
	return faults
}

// checkBlocks applies the rules for a text of many lines: forged headers, imports and blocks that stay open.
func checkBlocks(text string) []*Fault {
	var faults []*Fault
	add := func(line int, code, message string) {
		faults = append(faults, &Fault{Code: code, Line: line, Message: message})
	}
	var marks markdown
	regions, open := quoteRegions(text)
	start := 0
	for i, line := range strings.Split(text, "\n") {
		number := i + 1
		var quoted []span
		if strings.Contains(line, "@") {
			for _, s := range regions {
				quoted = append(quoted, span{s.from - start, s.to - start})
			}
		}
		start += len(line) + 1
		if strings.HasPrefix(strings.TrimLeftFunc(line, unicode.IsSpace), "=====") {
			add(number, CodeForgedHeader, "the line begins like the line above a layer")
		}
		if marks.next(line, number) || hasImport(line, quoted) {
			add(number, CodeImport,
				"a word begins with @, which some harnesses read as the import of a file; put it in back quotes or in a "+
					"fenced block of back quotes, with no open back quote, link or HTML before it")
		}
	}
	line := marks.open()
	if line == 0 && open >= 0 {
		line = 1 + strings.Count(text[:open], "\n")
	}
	if line > 0 {
		add(line, CodeFenceOpen,
			"back quotes, a fenced block, a block of HTML or the definition of a link are never closed, or readers of "+
				"Markdown do not agree where they end; put each fence on a line of its own")
	}
	return faults
}

// checkCharacters applies the rules that hold for one line of any text, at most one fault for each code.
func checkCharacters(line []rune, number int) []*Fault {
	var faults []*Fault
	add := func(code, message string) {
		faults = append(faults, &Fault{Code: code, Line: number, Message: message})
	}
	for _, r := range line {
		if isLineEnd(r) {
			add(CodeLineEnd, fmt.Sprintf("the line holds U+%04X; a line ends with a line feed only", r))
			break
		}
	}
	for i := range line {
		if isHidden(line, i) {
			add(CodeHidden, fmt.Sprintf("the line holds U+%04X, which a reader does not see", line[i]))
			break
		}
	}
	if !isNFC(line) {
		add(CodeNotNFC, "the line is not in the form NFC")
	}
	if keyForm.MatchString(string(line)) {
		add(CodeKey, "the line holds a key of Odin")
	}
	return faults
}

func isLineEnd(r rune) bool {
	switch r {
	case '\r', '\v', '\f', 0x85, 0x2028, 0x2029:
		return true
	}
	return false
}

const (
	nonJoiner     = 0x200C
	joiner        = 0x200D
	emojiSelector = 0xFE0F
	keycap        = 0x20E3
)

// isHidden says whether a reader does not see the character at i. A character that its neighbours need passes. The rule
// is the one of https://github.com/iRavenIO/brokkr at commit 911fd3d7743e, internal/facts, so that a text means the same
// in both, but for two places, which say why.
func isHidden(line []rune, i int) bool {
	r := line[i]
	before, after := rune(-1), rune(-1)
	if i > 0 {
		before = line[i-1]
	}
	if i+1 < len(line) {
		after = line[i+1]
	}
	switch {
	case r == '\t' || isLineEnd(r):
		return false
	case unicode.In(r, unicode.Cc, unicode.Co):
		return true
	case !unicode.Is(ignorable, r):
		return false
	case r == nonJoiner:
		return !joins(before) && !joins(after) || !isWord(before) || !isWord(after)
	case r == joiner:
		return (!joins(before) || !joins(after)) && (!isEmoji(before) || !isEmoji(after))
	case r == emojiSelector && isKeycap(before):
		// Brokkr also passes the selector alone, where a reader sees only the digit, and U+FE0E with a keycap.
		return after != keycap
	case r == 0xFE0E || r == emojiSelector:
		return !takesSelector(before)
	case r >= 0xFE00 && r <= 0xFE0D:
		return !unicode.In(before, unicode.Han, unicode.Sm, unicode.Myanmar, unicode.Phags_Pa)
	case r >= 0x180B && r <= 0x180D || r == 0x180F:
		return !unicode.Is(unicode.Mongolian, before) || unicode.Is(ignorable, before)
	case r >= 0xE0100 && r <= 0xE01EF:
		return !unicode.Is(unicode.Han, before)
	}
	// Brokkr passes U+FEFF at the start of a file. Here the text of a layer stands in the middle of the
	// merged one. The package skills passes it there, as Brokkr does.
	return true
}

// ignorable holds the characters that Unicode lists as ignored when they are shown (Default_Ignorable_Code_Point),
// and with them the separators of lines and the marks of notes.
var ignorable = &unicode.RangeTable{
	R16: []unicode.Range16{
		{Lo: 0x00AD, Hi: 0x00AD, Stride: 1}, {Lo: 0x034F, Hi: 0x034F, Stride: 1}, {Lo: 0x061C, Hi: 0x061C, Stride: 1},
		{Lo: 0x115F, Hi: 0x1160, Stride: 1}, {Lo: 0x17B4, Hi: 0x17B5, Stride: 1}, {Lo: 0x180B, Hi: 0x180F, Stride: 1},
		{Lo: 0x200B, Hi: 0x200F, Stride: 1}, {Lo: 0x2028, Hi: 0x202E, Stride: 1}, {Lo: 0x2060, Hi: 0x206F, Stride: 1},
		{Lo: 0x3164, Hi: 0x3164, Stride: 1}, {Lo: 0xFE00, Hi: 0xFE0F, Stride: 1}, {Lo: 0xFEFF, Hi: 0xFEFF, Stride: 1},
		{Lo: 0xFFA0, Hi: 0xFFA0, Stride: 1}, {Lo: 0xFFF0, Hi: 0xFFFB, Stride: 1},
	},
	R32: []unicode.Range32{
		{Lo: 0x1BCA0, Hi: 0x1BCA3, Stride: 1}, {Lo: 0x1D173, Hi: 0x1D17A, Stride: 1}, {Lo: 0xE0000, Hi: 0xE0FFF, Stride: 1},
	},
	LatinOffset: 1,
}

func isWord(r rune) bool {
	return !unicode.Is(ignorable, r) && (unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r))
}

// joins finds the letters and signs whose shape a joiner beside them changes.
func joins(r rune) bool {
	return r >= 0x064B && r <= 0x0655 || r == 0x0670 || !unicode.Is(ignorable, r) && unicode.In(r,
		unicode.Arabic, unicode.Syriac, unicode.Nko, unicode.Mongolian, unicode.Devanagari, unicode.Bengali,
		unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil, unicode.Telugu, unicode.Kannada,
		unicode.Malayalam, unicode.Sinhala, unicode.Khmer, unicode.Myanmar, unicode.Tibetan)
}

func isEmoji(r rune) bool {
	return r == emojiSelector || r >= 0x1F3FB && r <= 0x1F3FF || takesSelector(r)
}

func takesSelector(r rune) bool {
	switch r {
	case 0x203C, 0x2049, 0x2139, 0x3030:
		return true
	}
	return r >= 0x80 && unicode.In(r, unicode.So, unicode.Sm)
}

func isKeycap(r rune) bool {
	return r == '#' || r == '*' || r >= '0' && r <= '9'
}

// FindHidden returns the first character of a text that a reader does not see, and its line. The line is 0 when there is none.
func FindHidden(text string) (line int, hidden rune) {
	for one := range strings.SplitSeq(text, "\n") {
		line++
		runes := []rune(one)
		for i := range runes {
			if isHidden(runes, i) {
				return line, runes[i]
			}
		}
	}
	return 0, 0
}
