// Copied from https://github.com/iRavenIO/brokkr at commit 911fd3d7743e, internal/facts/load.go, without the path of
// a command. A difference is a fault here.

package skills

import (
	"regexp"
	"slices"
	"strings"
)

var openingFence = regexp.MustCompile("^[\\s>*+\\-0-9.)]*(`{3,}|~{3,})[^`]*!\\s*$")

// span is a part of a text, from its first byte up to its end.
type span struct{ from, to int }

// runsAtLoad finds each command that an agent runs while it loads this Markdown text, in the order of the text. It
// finds more than an agent would run, such as an example in a code block. Parts that overlap are given as one.
func runsAtLoad(text string) []string {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	spans := slices.Concat(fencedLines(text), fencedAnywhere(text), quoted(text))
	slices.SortFunc(spans, func(a, b span) int { return a.from - b.from })
	var commands []string
	for i := 0; i < len(spans); {
		whole := spans[i]
		for i++; i < len(spans) && spans[i].from < whole.to; i++ {
			whole.to = max(whole.to, spans[i].to)
		}
		if command := strings.TrimSpace(text[whole.from:whole.to]); command != "" {
			commands = append(commands, command)
		}
	}
	return commands
}

// fencedLines finds a block whose opening line ends in "!", up to a closing line of the same kind.
func fencedLines(text string) []span {
	var spans []span
	fence, start, at := "", 0, 0
	for line := range strings.SplitAfterSeq(text, "\n") {
		if fence == "" {
			if m := openingFence.FindStringSubmatch(line); m != nil {
				fence, start = m[1], at+len(line)
			}
		} else if bare := strings.TrimLeft(line, " \t>"); strings.HasPrefix(bare, fence) && strings.Trim(bare, fence[:1]+" \t\n") == "" {
			spans = append(spans, span{start, at})
			fence = ""
		}
		at += len(line)
	}
	if fence != "" {
		spans = append(spans, span{start, len(text)})
	}
	return spans
}

// fencedAnywhere finds three back quotes with "!" at any place in a line, up to the next three.
func fencedAnywhere(text string) []span {
	var spans []span
	for at := 0; ; {
		next := strings.Index(text[at:], "```!")
		if next < 0 {
			return spans
		}
		from := at + next + 4
		to := len(text)
		if end := strings.Index(text[from:], "```"); end >= 0 {
			to = from + end
		}
		spans = append(spans, span{from, to})
		at = to
	}
}

// quoted finds "!" directly before back quotes, up to as many back quotes.
func quoted(text string) []span {
	var spans []span
	for at := 0; ; {
		next := strings.Index(text[at:], "!`")
		if next < 0 {
			return spans
		}
		at += next + 1
		quotes := len(text[at:]) - len(strings.TrimLeft(text[at:], "`"))
		from, to := at+quotes, len(text)
		switch end := strings.Index(text[from:], text[at:from]); {
		case end >= 0:
			to = from + end
			at = to + quotes
		case quotes == 1:
			if end := strings.IndexByte(text[from:], '\n'); end >= 0 {
				to = from + end
			}
			at = to
		default: // Nothing closes it, so all that follows is shown.
			at = to
		}
		spans = append(spans, span{from, to})
	}
}
