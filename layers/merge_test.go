package layers

import (
	"bytes"
	"encoding/json"
	"errors"
	"go/parser"
	"go/token"
	"math/rand/v2"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/iRavenIO/einherjar/profile"
)

const vectors = "../testdata/vectors/"

type inline struct {
	Head         json.RawMessage `json:"head"`
	Instructions *string         `json:"instructions"`
	Cases        json.RawMessage `json:"cases"`
}

type vector struct {
	About   string          `json:"about"`
	Bases   []inline        `json:"bases"`
	Profile inline          `json:"profile"`
	Person  *inline         `json:"person"`
	Result  json.RawMessage `json:"result"`
	Fault   json.RawMessage `json:"fault"`
}

func (l inline) read(t *testing.T) *profile.Layer {
	t.Helper()
	var head struct{ Name string }
	if err := json.Unmarshal(l.Head, &head); err != nil {
		t.Fatal(err)
	}
	if head.Name == "" {
		head.Name = "person"
	}
	folder := filepath.Join(t.TempDir(), head.Name)
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	files := map[string][]byte{profile.HeadFile: l.Head}
	if l.Instructions != nil {
		files[profile.InstructionsFile] = []byte(*l.Instructions)
	}
	if l.Cases != nil {
		files[profile.CasesFile] = l.Cases
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(folder, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	layer, err := profile.Read(folder)
	if err != nil {
		t.Fatal(err)
	}
	return layer
}

func (v vector) layers(t *testing.T) (bases []*profile.Layer, agent, person *profile.Layer) {
	t.Helper()
	for _, base := range v.Bases {
		bases = append(bases, base.read(t))
	}
	if v.Person != nil {
		person = v.Person.read(t)
	}
	return bases, v.Profile.read(t), person
}

func read(t *testing.T, path string) vector {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var v vector
	if err := decoder.Decode(&v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return v
}

func same(t *testing.T, have any, want json.RawMessage) {
	t.Helper()
	data, err := json.Marshal(have)
	if err != nil {
		t.Fatal(err)
	}
	var a, b any
	if err := errors.Join(json.Unmarshal(data, &a), json.Unmarshal(want, &b)); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Errorf("have %s\nwant %s", data, want)
	}
}

func TestVectors(t *testing.T) {
	paths, err := filepath.Glob(vectors + "*.json")
	if err != nil || len(paths) == 0 {
		t.Fatalf("no vectors: %v", err)
	}
	for _, path := range paths {
		t.Run(filepath.Base(path), func(t *testing.T) {
			v := read(t, path)
			if (v.Result == nil) == (v.Fault == nil) || v.About == "" {
				t.Fatal("a vector says what it is about and has a result or a fault")
			}
			merged, err := Merge(v.layers(t))
			var fault *Fault
			switch {
			case err == nil && v.Result != nil:
				same(t, merged, v.Result)
			case errors.As(err, &fault) && v.Fault != nil:
				same(t, fault, v.Fault)
			default:
				t.Fatalf("have %+v, %v", merged, err)
			}
		})
	}
}

func TestOrderOfInput(t *testing.T) {
	bases, agent, person := read(t, vectors+"brings.json").layers(t)
	want, err := Merge(bases, agent, person)
	if err != nil {
		t.Fatal(err)
	}
	if len(bases) < 3 {
		t.Fatal("too few bases to put in another order")
	}
	chance := rand.New(rand.NewPCG(1, 2))
	for range 20 {
		chance.Shuffle(len(bases), func(i, j int) { bases[i], bases[j] = bases[j], bases[i] })
		first := bases[0]
		have, err := Merge(bases, agent, person)
		if err != nil || !reflect.DeepEqual(have, want) {
			t.Fatalf("have %+v, %v", have, err)
		}
		if bases[0] != first {
			t.Fatal("the merge changed its input")
		}
	}
}

func layer(kind profile.Kind, name, text string) *profile.Layer {
	return &profile.Layer{Kind: kind, Name: name, Instructions: text}
}

func TestBoundOfTheBases(t *testing.T) {
	agent := layer(profile.KindProfile, "a", "Text.\n")
	half := strings.Repeat("a", MaxBases/2)
	bases := []*profile.Layer{layer(profile.KindBase, "y", half), layer(profile.KindBase, "x", half)}
	if _, err := Merge(bases, agent, nil); err != nil {
		t.Error(err)
	}
	bases[0].Instructions += "a"
	_, err := Merge(bases, agent, nil)
	if err == nil || err.Error() != "bases_too_long: the bases together have 8193 bytes, more than 8192: x 4096, y 4097" {
		t.Error(err)
	}
}

func TestWrongLayers(t *testing.T) {
	base, agent := layer(profile.KindBase, "b", "Text."), layer(profile.KindProfile, "a", "Text.")
	for name, c := range map[string]struct {
		bases         []*profile.Layer
		agent, person *profile.Layer
		code          string
	}{
		"a profile as a base": {[]*profile.Layer{agent}, agent, nil, CodeWrongKind},
		"nil as a base":       {[]*profile.Layer{nil}, agent, nil, CodeWrongKind},
		"a base as a profile": {nil, base, nil, CodeWrongKind},
		"no profile":          {nil, nil, nil, CodeWrongKind},
		"a base as a person":  {nil, agent, base, CodeWrongKind},
		"a base twice":        {[]*profile.Layer{base, base}, agent, nil, CodeBaseTwice},
	} {
		var fault *Fault
		if merged, err := Merge(c.bases, c.agent, c.person); !errors.As(err, &fault) || fault.Code != c.code || merged != nil {
			t.Errorf("%s: have %v, %v", name, merged, err)
		}
	}
}

func TestImports(t *testing.T) {
	paths, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, spec := range file.Imports {
			name, err := strconv.Unquote(spec.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			first, _, _ := strings.Cut(name, "/")
			if strings.Contains(first, ".") && name != "github.com/iRavenIO/einherjar/profile" {
				t.Errorf("%s imports %s", path, name)
			}
		}
	}
}
