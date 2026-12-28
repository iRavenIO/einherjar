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
)

// joining holds the scripts whose letters need U+200C and U+200D.
var joining = []*unicode.RangeTable{
	unicode.Arabic, unicode.Syriac, unicode.Nko, unicode.Mongolian, unicode.Devanagari, unicode.Bengali,
	unicode.Gurmukhi, unicode.Gujarati, unicode.Oriya, unicode.Tamil, unicode.Telugu, unicode.Kannada,
	unicode.Malayalam, unicode.Sinhala,
}

// isHidden says whether a reader does not see the character at i: controls, format characters, private use, and
// what Unicode names as ignorable, except where writing needs it.
func isHidden(line []rune, i int) bool {
	r := line[i]
	switch {
	case r == '\t' || isLineEnd(r):
		return false
	case r == nonJoiner:
		return !joinsLetters(line, i)
	case r == joiner:
		return !joinsLetters(line, i) && !joinsEmoji(line, i)
	case r == emojiSelector:
		return i == 0 || !unicode.Is(emoji, line[i-1])
	case r >= 0x180B && r <= 0x180F && r != 0x180E:
		return i == 0 || !unicode.Is(unicode.Mongolian, line[i-1]) || !unicode.IsLetter(line[i-1])
	case unicode.Is(unicode.Prepended_Concatenation_Mark, r):
		return false
	}
	return unicode.In(r, unicode.Cc, unicode.Cf, unicode.Co, unicode.Variation_Selector,
		unicode.Other_Default_Ignorable_Code_Point)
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

// joinsLetters looks past the marks on the letter before i. The letter after it may begin with a sign of its own
// script, as in Bengali.
func joinsLetters(line []rune, i int) bool {
	before := i - 1
	for before >= 0 && unicode.IsMark(line[before]) {
		before--
	}
	if before < 0 || i+1 == len(line) || !unicode.IsLetter(line[before]) {
		return false
	}
	after := line[i+1]
	for _, script := range joining {
		if unicode.Is(script, line[before]) {
			return unicode.Is(script, after) && (unicode.IsLetter(after) || unicode.IsMark(after))
		}
	}
	return false
}

func joinsEmoji(line []rune, i int) bool {
	before := i - 1
	if before > 0 && line[before] == emojiSelector {
		before--
	}
	return before >= 0 && i+1 < len(line) && unicode.Is(emoji, line[before]) && unicode.Is(emoji, line[i+1])
}
