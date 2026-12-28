package profile

import (
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Readers of Markdown do not agree on every text, and a text can be written so that one reader sees a fenced
// block where another sees an import. So markdown keeps every reading that is possible after each line. An import
// passes only where all of them see code.
type markdown struct {
	states map[state]int // each possible state, with the line it began on; empty means text only
	// unsure is true after a back quote, a link or HTML that may reach into the next lines, up to an empty line.
	unsure bool
	// emphasis holds the marks *, _ and ~ that stood outside of code since the last empty line. Some readers close
	// emphasis even inside a code span.
	emphasis string
	// deep is true after a quote in a quote, up to an empty line. Some readers let a fence below it go on after the
	// quote has ended.
	deep bool
	// quotedDefinition is true after the definition of a link in a quote, up to an empty line: its title can go on
	// below, with or without the mark of the quote.
	quotedDefinition bool
}

type block int

const (
	inText block = iota
	inFence
	inNestedFence // below a list or a quote, so it can end with them
	inHTML
	inDefinition // of a link: [name]: address "title", which some readers let go on over the next lines
)

type state struct {
	block  block
	mark   byte
	length int
	indent int    // of a nested fence: a line this deep is surely inside; unknown when negative
	end    string // of HTML: what closes it; an empty line when empty. Of a definition: what comes next
}

var text = state{}

// next reads one line and says whether it holds an import.
func (m *markdown) next(line string, number int) bool {
	if m.states == nil {
		m.states = map[state]int{text: 0}
	}
	_, rest := indentation(line)
	container := containerMark.FindString(rest)
	m.deep = m.deep || strings.Count(container, ">") > 1
	defines := definitionStart.MatchString(rest[len(container):])
	code, plain := true, defines
	after := map[state]int{}
	quoted := true
	for s, began := range m.states {
		found, sure := s.step(line)
		code = code && sure
		quoted = quoted && s.mark == '`'
		plain = plain || s.block == inHTML
		if s.block == inDefinition {
			_, consumed := definition(s.end, line)
			plain = plain || consumed
		}
		for _, f := range found {
			start := began
			if f != s {
				start = number
			}
			after[f] = max(after[f], start)
			if m.deep && f != s && f.block == inNestedFence {
				after[state{block: inFence, mark: f.mark, length: f.length}] = number
			}
		}
	}
	if strings.Contains(container, ">") {
		for s := range after {
			defines = defines || s.block == inDefinition
		}
		m.quotedDefinition = m.quotedDefinition || defines
	}
	_, wasText := m.states[text]
	_, isText := after[text]
	m.states = after
	if code {
		return !quoted && hasImport(line, nil)
	}
	if isBlank(line) {
		// Some readers do not take a line with a tab as empty.
		if !strings.Contains(line, "\t") {
			m.unsure, m.emphasis, m.deep, m.quotedDefinition = false, "", false, false
		}
		return false
	}
	if !wasText && len(after) == 1 && isText || !isText {
		m.unsure, m.emphasis, m.deep, m.quotedDefinition = false, "", false, false
		return hasImport(line, nil)
	}
	spans := m.codeSpans(line)
	if plain || m.quotedDefinition {
		spans = nil
	}
	return hasImport(line, spans)
}

// open returns the line of a block that would reach into the next layer, or 0. The merge puts an empty line and a
// header between two layers.
func (m *markdown) open() int {
	end := markdown{states: m.states}
	end.next("", 0)
	end.next("=====", 0)
	line := 0
	for s, began := range end.states {
		if s != text {
			line = max(line, began)
		}
	}
	return line
}

// step returns the states that are possible after line, and whether line is surely code.
func (s state) step(line string) ([]state, bool) {
	depth, rest := indentation(line)
	switch s.block {
	case inFence:
		if depth <= 3 {
			switch s.closedBy(rest) {
			case closes:
				return []state{text}, false
			case mayClose:
				return []state{text, s}, false
			}
		}
		return []state{s}, true
	case inNestedFence:
		if rest == "" {
			return []state{s}, true
		}
		if depth == 0 && rest[0] != '>' {
			return textStep(line), false
		}
		if s.indent >= 0 && depth >= s.indent {
			switch closing := s.closedBy(rest); {
			case closing == closes && depth <= 3:
				return []state{text}, false
			case closing != stays:
				return []state{text, s}, false
			}
			return []state{s}, true
		}
		after := append(textStep(line), s)
		if s.closedBy(strings.TrimLeft(rest, "> \t")) != stays {
			after = append(after, text)
		}
		return after, false
	case inHTML:
		if s.end == "" {
			if line == "" {
				return []state{text}, false
			}
			return []state{text, s}, false
		}
		lower := strings.ToLower(line)
		if strings.Contains(lower, s.end) {
			return []state{text}, false
		}
		if strings.HasPrefix(s.end, "</") && rawEnd.MatchString(lower) {
			return []state{text, s}, false
		}
		return []state{s}, false
	case inDefinition:
		if rest == "" && (s.end == address || s.end == title) {
			return []state{text}, false
		}
		after, consumed := definition(s.end, line)
		if consumed {
			after = append(after, text)
		}
		return append(after, textStep(line)...), false
	}
	return textStep(line), false
}

// What comes next in a definition, when it is not the end of a title.
const (
	inLabel = "]"
	address = "address"
	title   = "title"
)

// definition reads on from the given part of a definition. It returns the state after the line if the definition
// can go on, and whether the line can belong to it.
func definition(next, line string) ([]state, bool) {
	stay := func(next string) []state { return []state{{block: inDefinition, end: next}} }
	rest := line
	if next == inLabel {
		at := unescaped(rest, "[]")
		if at < 0 {
			return stay(inLabel), true
		}
		if !strings.HasPrefix(rest[at:], "]:") {
			return nil, true
		}
		next, rest = address, rest[at+2:]
	}
	if next == address {
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			return stay(address), true
		}
		end := strings.IndexAny(rest, " \t")
		if close := strings.Index(rest, ">"); rest[0] == '<' && close > 0 {
			end = close + 1
		}
		if end < 0 {
			return stay(title), true
		}
		next, rest = title, rest[end:]
	}
	if next == title {
		rest = strings.TrimLeft(rest, " \t")
		if rest == "" {
			return stay(title), true
		}
		at := strings.IndexByte("\"'(", rest[0])
		if at < 0 {
			return nil, false
		}
		next, rest = "\"')"[at:at+1], rest[1:]
	}
	if unescaped(rest, next) < 0 {
		return stay(next), true
	}
	return nil, true
}

// unescaped returns the place of the first of chars in s that has no backslash before it, or -1.
func unescaped(s, chars string) int {
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			i++
		} else if strings.IndexByte(chars, s[i]) >= 0 {
			return i
		}
	}
	return -1
}

var (
	containerMark   = regexp.MustCompile(`^(?:[-+*](?:[ \t]+|$)|[0-9]{1,9}[.)](?:[ \t]+|$)|>[ \t]*)+`)
	definitionStart = regexp.MustCompile(`^\[(?:[^\[\]\\]|\\.)+\]:`)
	htmlStart       = regexp.MustCompile(`^<[A-Za-z/!?]`)
	rawStart        = regexp.MustCompile(`^<(script|pre|style|textarea)(?:[ \t>]|$)`)
	rawEnd          = regexp.MustCompile(`</(?:script|pre|style|textarea)>`)
)

// textStep reads a line that begins outside of any block.
func textStep(line string) []state {
	depth, rest := indentation(line)
	if mark, length := fence(rest); length > 0 {
		nested := state{block: inNestedFence, mark: mark, length: length, indent: depth}
		switch {
		case depth == 0:
			return []state{{block: inFence, mark: mark, length: length}}
		case depth <= 3:
			return []state{{block: inFence, mark: mark, length: length}, nested}
		}
		return []state{text, nested}
	}
	inner := rest[len(containerMark.FindString(rest)):]
	if mark, length := fence(inner); length > 0 {
		return []state{text, {block: inNestedFence, mark: mark, length: length, indent: -1}}
	}
	if strings.HasPrefix(inner, "[") {
		after, _ := definition(inLabel, inner[1:])
		return append(after, text)
	}
	if htmlStart.MatchString(inner) {
		lower := strings.ToLower(inner)
		end := ""
		if raw := rawStart.FindStringSubmatch(lower); raw != nil {
			end = "</" + raw[1] + ">"
		} else if strings.HasPrefix(lower, "<!--") {
			end = "-->"
		} else if strings.HasPrefix(lower, "<![cdata[") {
			end = "]]>"
		} else if strings.HasPrefix(lower, "<!") {
			end = ">"
		} else if strings.HasPrefix(lower, "<?") {
			end = "?>"
		}
		if end == "" || !strings.Contains(lower, end) {
			return []state{text, {block: inHTML, end: end}}
		}
	}
	return []state{text}
}

func isBlank(line string) bool {
	return strings.Trim(line, " \t") == ""
}

// indentation returns the columns before the text, with a tab stop every four columns, and the text. A line of
// spaces and tabs has no text.
func indentation(line string) (int, string) {
	depth := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ':
			depth++
		case '\t':
			depth += 4 - depth%4
		default:
			return depth, line[i:]
		}
	}
	return depth, ""
}

// fence returns the mark and the length of the fence that opens at the start of s; the length is 0 without one.
func fence(s string) (byte, int) {
	if s == "" || s[0] != '`' && s[0] != '~' {
		return 0, 0
	}
	length := len(s) - len(strings.TrimLeft(s, s[:1]))
	if length < 3 || s[0] == '`' && strings.Contains(s[length:], "`") {
		return 0, 0
	}
	return s[0], length
}

type closing int

const (
	stays closing = iota
	mayClose
	closes
)

func (s state) closedBy(line string) closing {
	mark := string(s.mark)
	length := len(line) - len(strings.TrimLeft(line, mark))
	switch rest := line[length:]; {
	case length < s.length:
		return stays
	case strings.Trim(rest, " ") == "":
		return closes
	case strings.TrimFunc(rest, func(r rune) bool { return r == '`' || r == '~' || unicode.IsSpace(r) }) == "":
		return mayClose
	}
	return stays
}

type span struct{ from, to int }

// codeSpans returns the code spans of a line that every reader sees. When the line holds something that can reach into
// the next one or that can hide a back quote, it returns none and sets unsure.
func (m *markdown) codeSpans(line string) []span {
	if m.unsure {
		return nil
	}
	m.unsure = true
	var spans []span
	word := 0
	for i := 0; i < len(line); i++ {
		switch line[i] {
		case ' ', '\t':
			word = i + 1
		case '*', '_', '~':
			m.emphasis += line[i : i+1]
		case '\\':
			if strings.HasPrefix(line[i+1:], "`") {
				return nil
			}
		case '<':
			if htmlStart.MatchString(line[i:]) {
				return nil
			}
		case '[':
			if !reaches(line[i+1:], "`[\\<", ']') {
				return nil
			}
		case ']':
			if strings.HasPrefix(line[i+1:], "(") && !reaches(line[i+2:], "`()[]<>\"'\\", ')') {
				return nil
			}
		case '`':
			before := strings.ToLower(line[word:i])
			length := len(line[i:]) - len(strings.TrimLeft(line[i:], "`"))
			end := closingRun(line, i+length, length)
			if end < 0 || strings.Contains(before, "://") || strings.Contains(before, "www.") ||
				strings.HasSuffix(before, "~") || strings.ContainsAny(line[i:end], "|"+m.emphasis) {
				return nil
			}
			spans = append(spans, span{i, end})
			i = end - 1
		}
	}
	m.unsure = false
	return spans
}

// reaches says whether s comes to end before any other character of stops.
func reaches(s, stops string, end byte) bool {
	at := strings.IndexAny(s, stops+string(end))
	return at >= 0 && s[at] == end
}

// closingRun returns the end of the next run of exactly length back quotes, or -1.
func closingRun(line string, from, length int) int {
	for i := from; i < len(line); {
		if line[i] != '`' {
			i++
			continue
		}
		run := len(line[i:]) - len(strings.TrimLeft(line[i:], "`"))
		i += run
		if run == length {
			return i
		}
	}
	return -1
}

// hasImport says whether a word outside of spans begins with @. Only a letter or a digit before it makes it a part
// of a word, as in an address: a reader that splits Markdown first sees the text of **@file** on its own.
func hasImport(line string, spans []span) bool {
	for i := 0; i < len(line); i++ {
		if line[i] != '@' {
			continue
		}
		next, _ := utf8.DecodeRuneInString(line[i+1:])
		if i+1 == len(line) || unicode.IsSpace(next) || inWord(line[:i]) {
			continue
		}
		covered := false
		for _, s := range spans {
			covered = covered || s.from < i && i < s.to
		}
		if !covered {
			return true
		}
	}
	return false
}

// inWord says whether an @ after before continues a word. A second @ in one address begins a text of its own.
func inWord(before string) bool {
	last, _ := utf8.DecodeLastRuneInString(before)
	if !unicode.IsLetter(last) && !unicode.IsDigit(last) {
		return false
	}
	address := strings.TrimRightFunc(before, func(r rune) bool {
		return unicode.IsLetter(r) || unicode.IsDigit(r) || strings.ContainsRune("._+-", r)
	})
	return !strings.HasSuffix(address, "@")
}

// quoteRegions reads a text as a harness does that knows no Markdown: it pairs each run of back quotes with the next
// place that holds as many, over all lines. open is the place of a run without a partner, or -1. Such a run would pair
// with one in the next layer.
func quoteRegions(s string) (regions []span, open int) {
	for i := 0; i < len(s); {
		at := strings.IndexByte(s[i:], '`')
		if at < 0 {
			break
		}
		i += at
		length := len(s[i:]) - len(strings.TrimLeft(s[i:], "`"))
		end := strings.Index(s[i+length:], s[i:i+length])
		if end < 0 {
			return regions, i
		}
		next := i + end + 2*length
		regions = append(regions, span{i, next})
		i = next
	}
	return regions, -1
}
