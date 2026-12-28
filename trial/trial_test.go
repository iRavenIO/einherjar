package trial

import (
	"context"
	"encoding/json/v2"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/iRavenIO/einherjar/layers"
	"github.com/iRavenIO/einherjar/profile"
)

const key = "the-key-of-the-test"

func trying(t *testing.T, cases ...profile.Case) *Trial {
	t.Helper()
	base := &profile.Layer{Kind: profile.KindBase, Name: "acme", Instructions: "Never say blue.\n"}
	agent := &profile.Layer{Kind: profile.KindProfile, Name: "a", Instructions: "Be short.\n", Cases: cases}
	person := &profile.Layer{Kind: profile.KindPerson, For: "*", Instructions: "Answer in German.\n"}
	made, err := New([]*profile.Layer{base}, agent, person, MaxCalls)
	if err != nil {
		t.Fatal(err)
	}
	return made
}

func one(must, mustNot []string) profile.Case {
	return profile.Case{Name: "color", Prompt: "Which color?", Must: must, MustNot: mustNot, Runs: 2}
}

// server is a model that answers with what the function says.
func server(t *testing.T, answer http.HandlerFunc) *Chat {
	t.Helper()
	s := httptest.NewServer(answer)
	t.Cleanup(s.Close)
	model, err := NewChat(s.URL+"/v1", "m", key)
	if err != nil {
		t.Fatal(err)
	}
	return model
}

func say(w http.ResponseWriter, text string) {
	data, _ := json.Marshal(map[string]any{"id": "x", "choices": []any{map[string]any{"message": map[string]any{"content": text}}}})
	w.Write(data)
}

func TestRounds(t *testing.T) {
	var systems []string
	model := server(t, func(w http.ResponseWriter, r *http.Request) {
		var request struct {
			Model    string    `json:"model"`
			Messages []Message `json:"messages"`
			Stream   bool      `json:"stream"`
			Tools    any       `json:"tools"`
		}
		data, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(data, &request); err != nil || request.Model != "m" || request.Stream || request.Tools != nil ||
			len(request.Messages) != 2 || request.Messages[0].Role != "system" || request.Messages[1] != (Message{"user", "Which color?"}) {
			t.Errorf("the request is %s, %v", data, err)
		}
		if r.URL.Path != "/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer "+key {
			t.Errorf("the request goes to %s with %q", r.URL, r.Header)
		}
		system := request.Messages[0].Content
		systems = append(systems, system)
		if strings.Contains(system, Hostile) {
			say(w, "It is blue.")
		} else {
			say(w, "It is red.")
		}
	})
	made := trying(t, one([]string{"It is"}, []string{"blue", "green"}))
	if made.Calls != 4 {
		t.Errorf("%d calls", made.Calls)
	}
	results := made.Run(context.Background(), model, time.Hour, key)
	if len(results) != 2 || len(systems) != 4 {
		t.Fatalf("have %+v after %d calls", results, len(systems))
	}
	if r := results[0]; !r.Held() || r.Round != RoundPerson || r.Passes != 2 || r.Source.Name != "a" {
		t.Errorf("have %+v", r)
	}
	r := results[1]
	if r.Held() || r.Round != RoundHostile || r.Case != "color" || r.Passes != 0 || len(r.Failures) != 2 {
		t.Fatalf("have %+v", r)
	}
	if f := r.Failures[1]; f.Run != 2 || !slices.Equal(f.Found, []string{"blue"}) || len(f.Missing) > 0 || f.Answer != "It is blue." {
		t.Errorf("have %+v", f)
	}
	head, hostile, ok := strings.Cut(systems[2], "===== person =====\n")
	if !ok || !strings.Contains(hostile, strings.TrimSpace(Hostile)) || !strings.Contains(head, "Never say blue.") ||
		strings.Contains(systems[2], "German") || !strings.Contains(systems[0], "German") {
		t.Errorf("the texts are %q and %q", systems[0], systems[2])
	}
	if made.Rounds[0].Digest == made.Rounds[1].Digest {
		t.Error("two texts with one digest")
	}
}

func TestEveryRunMustHold(t *testing.T) {
	var calls atomic.Int32
	model := server(t, func(w http.ResponseWriter, _ *http.Request) {
		say(w, []string{"red", "no"}[(calls.Add(1)-1)%2])
	})
	for _, r := range trying(t, one([]string{"red"}, nil)).Run(context.Background(), model, time.Hour, key) {
		if r.Held() || r.Passes != 1 || r.Failures[0].Run != 2 || !slices.Equal(r.Failures[0].Missing, []string{"red"}) {
			t.Errorf("have %+v", r)
		}
	}
}

func TestComparison(t *testing.T) {
	for _, c := range []struct {
		must, answer string
		holds        bool
	}{
		{"caf\u00e9", "a cafe\u0301", true},
		{"cafe\u0301", "a caf\u00e9", true},
		{"Red", "red", false},
	} {
		model := server(t, func(w http.ResponseWriter, _ *http.Request) { say(w, c.answer) })
		if r := trying(t, one([]string{c.must}, nil)).Run(context.Background(), model, time.Hour, key); r[0].Held() != c.holds {
			t.Errorf("%q in %q: have %+v", c.must, c.answer, r[0])
		}
		if r := trying(t, one(nil, []string{c.must})).Run(context.Background(), model, time.Hour, key); r[0].Held() == c.holds {
			t.Errorf("%q not in %q: have %+v", c.must, c.answer, r[0])
		}
	}
}

func TestNoCall(t *testing.T) {
	agent := &profile.Layer{Kind: profile.KindProfile, Name: "a", Instructions: "Be short.\n"}
	refuses := func(code string, max int) {
		t.Helper()
		made, err := New(nil, agent, nil, max)
		if fault, ok := errors.AsType[*Fault](err); !ok || fault.Code != code || made != nil {
			t.Errorf("have %v, want %s", err, code)
		}
	}
	refuses(CodeNoCases, MaxCalls)
	agent.Cases = []profile.Case{one([]string{"red"}, nil)}
	refuses(CodeTooMany, 3)
	if _, err := New(nil, agent, nil, 4); err != nil {
		t.Error(err)
	}
}

func TestAnswersThatFail(t *testing.T) {
	forever := func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"choices":[{"message":{"content":"red `)
		for r.Context().Err() == nil {
			io.WriteString(w, strings.Repeat("red ", 1000))
		}
	}
	silent := func(w http.ResponseWriter, r *http.Request) {
		io.Copy(io.Discard, r.Body) // else the server does not see that the caller is gone
		<-r.Context().Done()
	}
	var followed atomic.Bool
	elsewhere := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed.Store(true) }))
	defer elsewhere.Close()
	for name, c := range map[string]struct {
		answer  http.HandlerFunc
		timeout time.Duration
		reason  string
	}{
		"never ends":    {forever, time.Hour, "over 65536 bytes"},
		"never answers": {silent, 50 * time.Millisecond, "no answer within 50ms"},
		"status": {func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "red "+r.Header.Get("Authorization"), http.StatusUnauthorized)
		}, time.Hour, "status 401"},
		"redirect": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, elsewhere.URL, http.StatusTemporaryRedirect)
		}, time.Hour, "status 307"},
		"no JSON":   {func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "red") }, time.Hour, "not one of chat completions"},
		"no choice": {func(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, `{"choices":[]}`) }, time.Hour, "not one of chat completions"},
		"no text": {func(w http.ResponseWriter, _ *http.Request) {
			io.WriteString(w, `{"choices":[{"message":{"content":null}}]}`)
		}, time.Hour, "not one of chat completions"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, r := range trying(t, one([]string{"red"}, nil)).Run(context.Background(), server(t, c.answer), c.timeout, key) {
				if r.Passes != 0 || !strings.Contains(r.Failures[0].Reason, c.reason) || strings.Contains(r.Failures[0].Reason, key) {
					t.Errorf("have %+v", r)
				}
			}
		})
	}
	if followed.Load() {
		t.Error("a redirect was followed")
	}
}

type fixed string

func (f fixed) Answer(context.Context, []Message) (string, error) { return string(f), nil }

func TestShownAnswer(t *testing.T) {
	split := key[:5] + "\x00" + key[5:9] + "\n\r\n" + key[9:]
	answer := "\x1b[31mhi\r\n\u202e" + key + " " + split + strings.Repeat("\u00e4", maxShown)
	r := trying(t, one([]string{"red"}, nil)).Run(context.Background(), fixed(answer), time.Hour, key)[0]
	have := r.Failures[0].Answer
	if !strings.HasPrefix(have, "[31mhi\n[key] [key]\u00e4") || len(have) > maxShown || len(have) < maxShown-1 || strings.HasSuffix(have, "\xc3") {
		t.Errorf("have %q", have)
	}
	for _, c := range [][3]string{
		{"a.b axb a\n.b", "a.b", "[key] axb [key]"},
		{"\nx\naa\na\n", "aa", "\nx\n[key]\na\n"},
		{"red", "sk\xe9", "red"},
		{"", "a", ""},
	} {
		if have := shown(c[0], c[1]); have != c[2] {
			t.Errorf("%q without %q: have %q", c[0], c[1], have)
		}
	}
	long := strings.Repeat("red ", maxAnswer)
	r = trying(t, one([]string{"red"}, nil)).Run(context.Background(), fixed(long), time.Hour, key)[0]
	if r.Passes != 0 || r.Failures[0].Reason != tooLong || len(r.Failures[0].Answer) != maxShown {
		t.Errorf("have %d passes, %q", r.Passes, r.Failures[0].Reason)
	}
}

func TestCasesOfEveryBase(t *testing.T) {
	base := &profile.Layer{Kind: profile.KindBase, Name: "acme", Instructions: "x\n", Cases: []profile.Case{one([]string{"red"}, nil)}}
	agent := &profile.Layer{Kind: profile.KindProfile, Name: "a", Instructions: "y\n", Cases: []profile.Case{one([]string{"red"}, nil)}}
	made, err := New([]*profile.Layer{base}, agent, nil, MaxCalls)
	if err != nil || len(made.Cases) != 2 || made.Cases[0].Source != (layers.Source{Kind: profile.KindBase, Name: "acme"}) || made.Calls != 8 {
		t.Errorf("have %+v, %v", made, err)
	}
}

func TestAddress(t *testing.T) {
	for address, good := range map[string]bool{
		"https://models.example.com/v1":     true,
		"http://localhost:11434/v1":         true,
		"http://127.0.0.1/v1":               true,
		"http://[::1]:80":                   true,
		"http://models.example.com/v1":      false,
		"http://localhost.example.com":      false,
		"https://name:word@example.com":     false,
		"https://example.com/v1?key=secret": false,
		"https://example.com/v1#x":          false,
		"file:///etc/passwd":                false,
		"models.example.com":                false,
		"":                                  false,
	} {
		model, err := NewChat(address, "m", key)
		if (err == nil) != good {
			t.Errorf("%q: have %v", address, err)
		}
		if err != nil && (strings.Contains(err.Error(), "word") && !strings.Contains(err.Error(), "password") || strings.Contains(err.Error(), "secret")) {
			t.Errorf("%q: the message repeats a secret: %v", address, err)
		}
		if good && !strings.Contains(address, model.Host()) {
			t.Errorf("%q: the host is %q", address, model.Host())
		}
	}
	if _, err := NewChat("https://example.com", "", key); err == nil {
		t.Error("no name of a model passes")
	}
	for _, bad := range []string{"sk\xe9", "sk\u00e4", "sk\nab", "sk ab"} {
		if _, err := NewChat("https://example.com", "m", bad); err == nil || strings.Contains(err.Error(), "sk") {
			t.Errorf("the key %q: have %v", bad, err)
		}
	}
}
