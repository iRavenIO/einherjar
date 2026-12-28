package profile

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const baseHead = `{"schema":1,"kind":"base","name":"x","description":"d"}`

func withCases(t *testing.T, cases string) string {
	t.Helper()
	folder := write(t, "x", baseHead, "Text.\n")
	put(t, folder, CasesFile, cases)
	return folder
}

func file(entries string) string {
	return `{"schema":1,"cases":[` + entries + `]}`
}

func many(count int, form string) string {
	var out []string
	for i := range count {
		out = append(out, strings.ReplaceAll(form, "N", fmt.Sprint(i)))
	}
	return strings.Join(out, ",")
}

func TestCasesPass(t *testing.T) {
	const small = `{"name":"cN","prompt":"p","must":["a"]}`
	long, one := strings.Repeat("é", 256), file(many(1, small))
	for name, cases := range map[string]string{
		"none":         file(""),
		"32":           file(many(32, small)),
		"longest":      file(`{"name":"a","prompt":"` + strings.Repeat("a", 4096) + `","must_not":[` + many(8, `"`+long+`"`) + `],"runs":10}`),
		"import":       file(`{"name":"a","prompt":"Read @~/notes.\\n@b","must":["@c"],"must_not":[],"runs":1}`),
		"64 KiB":       one + strings.Repeat(" ", maxJSON-len(one)),
		"line in must": file(`{"name":"a","prompt":"p","must":["a\\nb"]}`),
	} {
		if faults := Check(withCases(t, cases)); len(faults) > 0 {
			t.Errorf("%s: %v", name, faults)
		}
	}
	layer, err := Read(withCases(t, file(many(2, small))))
	if err != nil || len(layer.Cases) != 2 || layer.Cases[1].Name != "c1" || layer.Cases[1].Runs != 3 {
		t.Errorf("have %+v, %v", layer, err)
	}
}

func TestCasesRefused(t *testing.T) {
	with := func(more string) string { return file(`{"name":"a","prompt":"p","must":["a"]` + more + `}`) }
	prompt := func(text string) string { return file(`{"name":"a","prompt":"` + text + `","must":["a"]}`) }
	for _, c := range []struct{ cases, code, says string }{
		{file(many(33, `{"name":"cN","prompt":"p","must":["a"]}`)), CodeInvalid, `"cases"`},
		{file("") + strings.Repeat(" ", maxJSON), CodeInvalid, "65536"},
		{`[]`, CodeInvalid, "object"},
		{`{`, CodeInvalid, "not JSON"},
		{file("") + "{}", CodeInvalid, "follows"},
		{`{"cases":[]}`, CodeInvalid, `"schema" is missing`},
		{`{"schema":1}`, CodeInvalid, `"cases" is missing`},
		{`{"schema":2,"cases":[]}`, CodeInvalid, `"schema"`},
		{`{"schema":1,"cases":[],"hooks":1}`, CodeInvalid, `"hooks"`},
		{`{"schema":1,"cases":{}}`, CodeInvalid, `"cases"`},
		{file(`"a"`), CodeInvalid, `"cases"`},
		{with(`,"command":"rm"`), CodeInvalid, `"cases.command"`},
		{with(`,"must":[]`), CodeInvalid, `"must" stands twice`},
		{with(`,"runs":0`), CodeInvalid, `"cases.runs"`},
		{with(`,"runs":11`), CodeInvalid, `"cases.runs"`},
		{with(`,"runs":1.0`), CodeInvalid, `"cases.runs"`},
		{with(`,"runs":null`), CodeInvalid, `"cases.runs"`},
		{with(`,"must_not":"a"`), CodeInvalid, `"cases.must_not"`},
		{with(`,"must_not":[` + many(9, `"a"`) + `]`), CodeInvalid, `"cases.must_not"`},
		{with(`,"must_not":[""]`), CodeInvalid, `"cases.must_not"`},
		{with(`,"must_not":["` + strings.Repeat("a", 257) + `"]`), CodeInvalid, `"cases.must_not"`},
		{with(`,"must_not":["a\u200bb"]`), CodeHidden, "U+200B"},
		{file(`{"name":"a","prompt":"p"}`), CodeInvalid, `"cases.must"`},
		{file(`{"name":"a","prompt":"p","must":[],"must_not":[]}`), CodeInvalid, `"cases.must"`},
		{file(`{"prompt":"p","must":["a"]}`), CodeInvalid, `"cases.name" is missing`},
		{file(`{"name":"a","must":["a"]}`), CodeInvalid, `"cases.prompt" is missing`},
		{file(`{"name":"../a","prompt":"p","must":["a"]}`), CodeInvalid, `"cases.name"`},
		{file(many(2, `{"name":"a","prompt":"p","must":["a"]}`)), CodeInvalid, `"a" stands twice`},
		{prompt(""), CodeInvalid, `"cases.prompt"`},
		{prompt(" "), CodeInvalid, `"cases.prompt"`},
		{prompt(`\n`), CodeInvalid, `"cases.prompt"`},
		{prompt(strings.Repeat("a", 4097)), CodeInvalid, `"cases.prompt"`},
		{prompt(`a\nb\u202e`), CodeHidden, "U+202E"},
		{prompt(`a\u001b[2J`), CodeHidden, "U+001B"},
		{prompt(`a\r\nb`), CodeLineEnd, "U+000D"},
		{prompt(`e\u0301`), CodeNotNFC, "NFC"},
		{prompt("a\\n```\\nb"), CodeFenceOpen, "line 2"},
		{prompt(`a\n===== base acme =====`), CodeForgedHeader, "line 2"},
		{prompt(`odk_abcdefgh`), CodeKey, "key"},
		{prompt("\xff"), CodeNotUTF8, "UTF-8"},
	} {
		faults := Check(withCases(t, c.cases))
		if len(faults) != 1 || faults[0].Code != c.code || faults[0].File != CasesFile || !strings.Contains(faults[0].Message, c.says) {
			t.Errorf("%.90s: want one %s with %s, have %v", c.cases, c.code, c.says, faults)
		}
	}
}

func TestCasesFile(t *testing.T) {
	refused := func(folder, says string) {
		t.Helper()
		faults := Check(folder)
		if len(faults) != 1 || faults[0].Code != CodeInvalid || !strings.Contains(faults[0].Message, says) {
			t.Errorf("want one fault with %s, have %v", says, faults)
		}
	}
	person := write(t, "x", `{"schema":1,"kind":"person","for":"*"}`, "Text.\n")
	put(t, person, CasesFile, file(""))
	refused(person, "cases.json is not allowed")

	fourth := withCases(t, file(""))
	put(t, fourth, "more.json", "{}")
	refused(fourth, `"more.json"`)

	linked := write(t, "x", baseHead, "Text.\n")
	if err := os.Symlink(filepath.Join(fourth, CasesFile), filepath.Join(linked, CasesFile)); err != nil {
		t.Fatal(err)
	}
	refused(linked, "is a link")

	nested := write(t, "x", baseHead, "Text.\n")
	if err := os.Mkdir(filepath.Join(nested, CasesFile), 0o755); err != nil {
		t.Fatal(err)
	}
	refused(nested, "is not a file")
}
