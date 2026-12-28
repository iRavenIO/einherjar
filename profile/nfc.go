package profile

import (
	"slices"
	"sync"
	"unicode/utf8"
)

// The standard library has no public check of NFC, so this file has one. Its table is written and held to
// golang.org/x/text by a test.

const (
	hangulBase = 0xAC00
	leadBase   = 0x1100
	vowelBase  = 0x1161
	tailBase   = 0x11A7
	vowelCount = 28 * 21
	leadCount  = 19
)

type nfcTable struct {
	parts map[rune][]rune // one step of the decomposition
	pairs map[[2]rune]rune
	class map[rune]uint8
}

var nfc = sync.OnceValue(func() nfcTable {
	t := nfcTable{map[rune][]rune{}, map[[2]rune]rune{}, map[rune]uint8{}}
	composed := []rune(nfcComposed)
	for i := 0; i < len(composed); i += 3 {
		pair := [2]rune{composed[i+1], composed[i+2]}
		t.parts[composed[i]] = pair[:]
		t.pairs[pair] = composed[i]
	}
	for _, d := range nfcDecomposed {
		r, size := utf8.DecodeRuneInString(d)
		t.parts[r] = []rune(d[size:])
	}
	for _, c := range nfcClasses {
		for r := c.from; r <= c.to; r++ {
			t.class[r] = c.class
		}
	}
	return t
})

func (t nfcTable) decompose(out []rune, r rune) []rune {
	if s := r - hangulBase; s >= 0 && s < leadCount*vowelCount {
		out = append(out, leadBase+s/vowelCount, vowelBase+s%vowelCount/28)
		if s%28 > 0 {
			out = append(out, tailBase+s%28)
		}
		return out
	}
	parts, ok := t.parts[r]
	if !ok {
		return append(out, r)
	}
	for _, p := range parts {
		out = t.decompose(out, p)
	}
	return out
}

func (t nfcTable) compose(a, b rune) (rune, bool) {
	if l, v := a-leadBase, b-vowelBase; l >= 0 && l < leadCount && v >= 0 && v < 21 {
		return hangulBase + l*vowelCount + v*28, true
	}
	if s, tail := a-hangulBase, b-tailBase; s >= 0 && s < leadCount*vowelCount && s%28 == 0 && tail > 0 && tail < 28 {
		return a + tail, true
	}
	r, ok := t.pairs[[2]rune{a, b}]
	return r, ok
}

// isNFC takes the line apart, puts it together again and compares.
func isNFC(line []rune) bool {
	if !slices.ContainsFunc(line, func(r rune) bool { return r >= 0x300 }) {
		return true
	}
	t := nfc()
	var apart []rune
	for _, r := range line {
		apart = t.decompose(apart, r)
	}
	for from := 0; from < len(apart); from++ {
		to := from
		for to < len(apart) && t.class[apart[to]] > 0 {
			to++
		}
		slices.SortStableFunc(apart[from:to], func(a, b rune) int { return int(t.class[a]) - int(t.class[b]) })
		from = to
	}
	var together []rune
	starter, last := -1, uint8(0)
	for _, r := range apart {
		class := t.class[r]
		if starter >= 0 && (last < class || starter == len(together)-1) {
			if c, ok := t.compose(together[starter], r); ok {
				together[starter] = c
				continue
			}
		}
		if class == 0 {
			starter = len(together)
		}
		last = class
		together = append(together, r)
	}
	return slices.Equal(line, together)
}
