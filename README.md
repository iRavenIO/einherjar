# Einherjar

A library and a command for the profiles of Odin. A profile is the definition of an agent: what it is told, which model it asks for, which limits it asks for.

**It is being built.** Einherjar is not a service: it has no server, no database and no key. Today the first package works: it reads a profile from a folder and refuses everything that the form does not allow. There is no command yet.

## What works

The Go package `github.com/iRavenIO/einherjar/profile`. It imports the standard library only.

```go
layer, err := profile.Read("profiles/code-reviewer") // the layer, or the first fault
faults := profile.Check("profiles/code-reviewer")    // every fault
```

## What comes next

- The merge of the layers: the organization, the profile and the person.
- A plan of what to write where, so that a harness reads the profile, with a report of what the harness did not take.
- The command `einherjar`.

## The form of a layer

A layer is a folder with the files `profile.json` and `instructions.md`, if you like `cases.json`, and nothing else. There are two examples in [`testdata/profiles`](testdata/profiles): `code-reviewer` and `persian-editor`.

```json
{ "schema": 1, "kind": "profile", "name": "code-reviewer",
  "description": "Reviews a change before it is pushed.",
  "model": { "name": "large", "effort": "high",
             "by_agent": { "claude-code": { "model": "opus" } } },
  "limits": { "turns": 60, "minutes": 30, "model_calls": 300 },
  "open": ["model.effort", "limits"],
  "skills": [{ "name": "review-checklist",
               "digest": "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef" }] }
```

| Key | `profile` | `base` | `person` |
|---|---|---|---|
| `schema` (1), `kind` | required | required | required |
| `name`: 1 to 64 of `a-z`, `0-9` and single hyphens; equals the folder's name | required | required | not allowed |
| `for`: a profile's name, or `*` | not allowed | not allowed | required |
| `description`: 1 to 1024 characters | required | required | not allowed |
| `model.name`, `model.effort`: 1 to 64 characters without a space | optional | not allowed | optional |
| `model.by_agent`: from the id of a harness to its `model` and `effort` | optional | not allowed | not allowed |
| `limits.turns`, `.minutes`, `.model_calls`: whole numbers from 1 to 1,000,000 | optional | not allowed | optional |
| `open`: what a person may change: `model`, `model.effort`, `limits` | optional | not allowed | not allowed |
| `skills` (at most 32), `plugins` (16), `apps` (16): what the agent brings, each with its `name` and `digest` | optional | optional | not allowed |
| `default`: the name of the profile with which the people of a base start | not allowed | optional | not allowed |
| `cases.json`: at most 64 KiB | optional | optional | not allowed |
| `instructions.md` | required, at most 16 KiB | required, at most 16 KiB | optional, at most 4 KiB |

A profile never decides a right. There is no key for a permission, a hook, a command, a server or a tool, and an unknown key refuses the folder. The digests are read and checked for their form; nothing is fetched yet.

`cases.json` holds cases that try the text against a model. Nothing runs them yet:

```json
{ "schema": 1,
  "cases": [{ "name": "finds-the-leak", "prompt": "Review this change: ...",
              "must": ["Close"], "must_not": ["looks good"], "runs": 3 }] }
```

There are at most 32 cases. A `prompt` has 1 to 4096 bytes and follows the rules for the instructions, but an `@` in it passes, since no harness reads it. `must` and `must_not` hold at most 8 texts of 1 to 256 characters each, and one of them is not empty. `runs` is 1 to 10, and 3 when it is not given.

## Why a folder is refused

| Code | The reason |
|---|---|
| `profile_invalid` | A key that is unknown, missing, not allowed or has a wrong value; a missing file, a file that does not belong there or a link in the folder |
| `reserved_key` | One of the keys `knowledge`, `memory` and `role`, or a folder `knowledge` or `memory`: they are kept for later |
| `text_too_long` | The text is over its bound. It is never cut |
| `hidden_character` | A character that a reader does not see: a direction control, a tag, a zero width character, a control character, private use. U+200C and U+200D pass where a script or an emoji needs them |
| `import_found` | A word that begins with `@`. Some harnesses read it as "put this file here". It passes in back quotes and in a block fenced with back quotes, if every reader agrees that it is code. A block fenced with `~~~` does not count: some harnesses know back quotes only. An address like `a@b.example` passes |
| `fence_open` | Back quotes, a fenced block, a block of HTML or the definition of a link that are not closed, so that they would reach into the next layer |
| `forged_header` | A line that begins with `=====`, like the line that will stand above each layer |
| `key_found` | A key of Odin in the text |
| `not_utf8`, `not_nfc`, `line_end` | The text is not UTF-8, not in the form NFC, or has a line end other than the line feed |

## Build and test

You need Go 1.27, and `staticcheck` for `make check`.

```sh
make build
make check
make test
```

`go test -run '^$' -fuzz FuzzRead -fuzztime 60s ./profile` feeds the reader with chance input.

## Part of Odin

Odin is a back end for AI agents that you run yourself: sign-in, a gateway to models, traces, and encrypted data for each person. Those parts work today. See [odin.iraven.io](https://odin.iraven.io). The charts are in [`asgard`](https://github.com/iRavenIO/asgard).

The parts of Odin have names from the old stories of the North. The Einherjar are the chosen fighters in the hall of Odin.

## Licence

Apache License 2.0. See [LICENSE](LICENSE).
