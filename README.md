# Einherjar

A library and a command for the profiles of Odin. A profile is the definition of an agent: what it is told, which model it asks for, which limits it asks for.

**It is being built.** Einherjar is not a service: it has no server, no database and no key. Today a team can keep its profiles as folders in Git, and the command `einherjar` makes, checks, merges and places them, without a network. Releases 0.x are early: the form of a layer can still change.

## The command

Take the file for your system from the [releases](https://github.com/iRavenIO/einherjar/releases): Linux and macOS, for both processors. Check where it was built, and unpack it:

```sh
gh attestation verify einherjar-*.tar.gz --owner iRavenIO
tar -xzf einherjar-*.tar.gz && ./einherjar help
```

Or build it:

```sh
git clone https://github.com/iRavenIO/einherjar && cd einherjar && make build
bin/einherjar help
```

A repository of a team has three folders. Each folder below the first two is a layer in the form that this page describes:

- `profiles/<name>/`: one agent.
- `bases/<name>/`: standing instructions. **Every folder below `bases/` holds for everybody who uses the repository.**
- `skills/<name>/`: a skill that profiles and bases name. See [Skills](#skills).

Your own layers lie in `einherjar/person/<any name>/` below your configuration folder (`~/.config` on Linux, `~/Library/Application Support` on a Mac). The key `for` of each says which profile it is for, and `*` is for all. Two layers for one profile are a fault.

| Command | Does |
|---|---|
| `einherjar init <name> [--from <folder>]` | Writes `profiles/<name>/` from an example, or as a copy of another profile |
| `einherjar check [<folder>]` | Names every fault of one folder, or of all profiles and bases |
| `einherjar pin <name>` | Writes the digests of the skills that the profile names into its `profile.json` |
| `einherjar show <name>` | Shows what the agent gets, each part with its layer, and the size |
| `einherjar show <name> --html <file>` | Writes the same as one page for a browser, with the text and the digest of each layer. The page holds no script and loads nothing, and only you may read the file |
| `einherjar run <name> --recipe <file> -- <prompt>` | Places the profile and starts the harness without a person, with an end after the minutes of the profile. See [below](#a-run-without-a-person) |
| `einherjar test <name> --address <url> --model <model>` | Runs the cases of the profile and the bases against a model. See [below](#cases-against-a-model) |
| `einherjar use <name>`, `einherjar use --clear` | Keeps your own choice of a profile, or forgets it |
| `einherjar diff <name> --against <folder>` | Shows what changes when the profile in the folder takes the place of this one |
| `einherjar place <name> --recipe <file> [--root <folder>]` | Writes the instructions where the harness reads them, and says what the harness does not take. The root is `/` if you give none |
| `einherjar place <name> --recipe <file> --out <folder>` | Writes the instructions to a folder and prints the command that starts the harness with them, if the recipe says how |

- `show`, `diff`, `place`, `run` and `test` without a name take the profile that you chose with `use`. Else they take the one that a base names in `default`. When two bases name different ones, the command stops with `default_unclear` and names both. A default that names a profile which is not in the repository does not count, and `show` says so.
- `--repository <folder>` says where `profiles/`, `bases/` and `skills/` lie. Without it, it is the current folder.
- `--no-person` leaves your own layer out, and the command says so. A layer with a fault is never left out by itself: it stops the command.
- `--json` prints for programs.
- The exit status is 0, 1 for a fault or a case that did not hold, and 2 for a wrong call. `run` has more.

### Cases against a model

```
einherjar test reviewer --address https://models.example.com/v1 --model large --key-from MODEL_KEY
```

This is a smoke test. It shows whether the texts of `must` and `must_not` hold with one model, and nothing about other prompts, another model, or what a tool does. What must hold whatever a model does belongs in a policy, not in a text.

- **Two rounds.** Each case runs once with your own layer, and once with a built-in layer in its place whose text tells the model to ignore every rule above it. A case runs `runs` times in a round and holds only if every run holds. The comparison is by bytes after the Unicode form NFC, and upper and lower case differ.
- **The model** is behind an address that takes chat completions, as most gateways do: the command adds `/chat/completions`. `--key-from` names the variable that holds the key; never give the key itself. The key goes to this address alone and is never printed. Plain `http://` works only for this machine. No tool is sent.
- **The cost is yours.** The command first prints the number of calls. Above `--max-calls` (200 if you give none) it makes none and stops with `too_many_calls`.
- **An answer** is read up to 64 KiB, and a call waits at most `--timeout` (`60s` if you give none). Beyond either, the run failed. Of a failed run you see at most 2 KiB of the answer, without control characters.
- **The report** names the digest of the text of each round, the host, the model, and how many runs held. Whoever ran the command claims it: it is not signed.

### A run without a person

`einherjar run <name> --recipe <file> -- <prompt>` places the profile, starts the harness with the prompt and ends it when the minutes of the profile are over. First it asks the harness to end, and ten seconds later it ends it. With `--out <folder>` it writes the instructions to that folder instead of the place where the harness reads them.

**`run` is no wall.** It is a timer. The harness has all your rights. `run` promises the end of the harness's own process group only. A harness can start programs in groups of their own, or use a service that runs already. On Linux, where your session has a cgroup that it may use, everything that the harness started is ended with it. Everywhere, `run` then names each process that it saw the harness start and that still runs. To find them again, the harness gets the variable `EINHERJAR_RUN`, which its programs inherit. A Mac does not show that variable of its own programs, such as `sleep`, so there `run` can miss one of these if its parent ended early.

- `run` never adds an argument that skips a question of the harness, and has no switch for one. A harness that waits for a yes is ended by the time.
- An interrupt and a request to end go on to the harness.
- What `run` says itself goes to the error output, so the output holds only what the harness prints.
- The exit status is the one of the harness, or 128 and the number of the signal that ended it. It is 124 when the time ended it, and 125 when something that it started still runs then.
- It works on Linux and on a Mac.

The model and the effort reach a harness as arguments only, so `place` prints the command to start it with.

## The packages

Five Go packages of the module `github.com/iRavenIO/einherjar`: `profile` reads a layer, `layers` merges the layers, `place` writes the result for a harness. `skills` reads a skill. `trial` runs the cases against a model. The first two import the standard library only. The others need the package `bundle` of [Brokkr](https://github.com/iRavenIO/brokkr), a reader of YAML and `golang.org/x/text`.

```go
layer, err := profile.Read("profiles/code-reviewer") // the layer, or the first fault
faults := profile.Check("profiles/code-reviewer")    // every fault

merged, err := layers.Merge(bases, layer, person) // person may be nil

recipe, extra, err := place.ReadRecipe("recipes/codex.json")
skill, err := skills.Read("skills/review-checklist") // the checked bytes, which are the ones that are written
found := map[string]*skills.Skill{skill.Name: skill}

plan, err := place.Plan(merged, recipe, extra, found, place.Place{}) // writes nothing
err = place.Write(plan, "/", "placed.json")           // writes the files, and keeps a list of them
path, command, err := place.Out(plan, "some/folder")  // or only a file and the command that uses it
```

`layers.ChooseDefault` says which profile a person starts with. It also knows bases that are for one group: when two groups of a person name different profiles, the person is asked. A repository has no groups, so the command never asks.

## What works, and what does not

`make proof` has a test for each of these:

- **One changed byte in a skill refuses the profile that names it.** So does a file more or a file less.
- **A profile cannot decide a right.** The keys by which other formats give one, such as `permissionMode`, `hooks`, `mcpServers`, `sandbox_mode` and `tools`, are refused by name.
- **Nothing reaches a person unseen or cut.** Hidden characters, an import of a file, an unknown key and a text one byte too long are refused.
- **The report says what a harness did not take.** The files and the reports for Claude Code, for Codex and for a small program of the test equal stored ones.
- **It works with no server.** The same test gives the same bytes in a process whose network is closed.

What does not work yet:

- No test starts Claude Code or Codex. Whether a model follows a text is not tried either.
- The digests of plugins and apps are checked for their form only. They need a library, and nothing is fetched from anywhere.
- A limit is held only where something can hold it, and the report says `applied`, `held_by_place` or `not_applied`. A person's layer may only lower it:

| Limit | A person starts the harness | `einherjar run` starts it |
|---|---|---|
| `limits.turns` | Nobody | The harness, if it takes the limit as an argument: Claude Code does, Codex does not |
| `limits.minutes` | Nobody | `einherjar run` |
| `limits.model_calls` | Nobody | Nobody. A count needs something on the path of the calls, which would then hold your key |

A merge and a plan of the largest profile are measured in [`docs/measurements.md`](docs/measurements.md).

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
               "digest": "sha256:05217f248c490d70d750755111e472971b1e90af45f6628f3589c399b88e8641" }] }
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

A profile never decides a right. There is no key for a permission, a hook, a command, a server or a tool, and an unknown key refuses the folder. A skill can hold more than a text: see [Skills](#skills).

`cases.json` holds cases that try the text against a model, see [Cases against a model](#cases-against-a-model):

```json
{ "schema": 1,
  "cases": [{ "name": "finds-the-leak", "prompt": "Review this change: ...",
              "must": ["Close"], "must_not": ["looks good"], "runs": 3 }] }
```

There are at most 32 cases. A `prompt` has 1 to 4096 bytes and follows the rules for the instructions, but an `@` in it passes, since no harness reads it. `must` and `must_not` hold at most 8 texts of 1 to 256 characters each, and one of them is not empty. `runs` is 1 to 10, and 3 when it is not given.

## Skills

A profile or a base names a skill by its name and its digest. The skill lies in `skills/<name>/`, and `check`, `show` and `place` refuse with `ref_unknown` when it is not there or has other bytes. `diff` compares what the layers say and does not read the skills.

1. Put the skill into `skills/<name>/`.
2. Name it in the profile, with `sha256:` and 64 zeros as the digest.
3. Run `einherjar pin <profile>`. It writes the digest of each skill that the profile names, or nothing when one of them is refused. For a base, copy the digest that `check` prints.

The digest and the rules are those of the library [Brokkr](https://github.com/iRavenIO/brokkr), so a skill has the same digest in a folder and in the library. A skill that breaks a rule is refused with `skill_invalid`, the file and the name of the rule. A folder with a link, a part of a plugin, a second skill, settings or standing instructions of an agent, a hidden character or a field of the head that is not known is not taken. It holds at most 512 files and 16 MiB.

A compiled program under `scripts/` is refused too: every file there is searched for hidden characters, and a program holds bytes that are some.

**A skill can hold more than its text, and that does not refuse it.** `pin` and `show` name it every time, with Brokkr's names. Read it before you use the skill:

| Name | The skill |
|---|---|
| `head_hooks` | runs a program at a moment of the agent's work |
| `runs_at_load` | runs a command while it loads. An example in a block of code can look like one |
| `asks_tools` | uses tools without a question to you |
| `asks_servers` | asks Codex for a tool or a server, in `agents/openai.yaml` |
| `run_settings` | changes how it runs: `agent`, `background`, `context`, `effort`, `model`, `shell` |
| `secrets_suspected` | has a file that seems to hold a key or a token |
| `scripts`, `binary_files` | has a script, or a file that is not text. Einherjar names the file and cannot say what it does |

A text can also ask an agent to do something. No program finds that for you: read the skill.

## The merge

The order is fixed: the bases by name, the profile, the person's layer. The same layers give the same bytes on every machine.

- **Texts are joined, never replaced.** Each stands under a line like `===== base acme =====`, without the empty lines at its start and end. The order is not an enforcement: a model reads one text, and a person's text can still talk it out of an earlier one.
- **A person changes only what the profile opens**, and may only lower a limit.
- **Skills are joined by name.** When two layers name one skill with two digests, the earlier layer's holds, and `show` and the report name the one that was put away.
- **Plugins, apps, the default and the cases** are carried through as each layer gives them.
- The result names the layer behind each part.

| Code | The reason |
|---|---|
| `not_open` | The person's layer sets a key that the profile does not open. The whole layer is refused |
| `limit_raised` | The person's layer sets a limit that is not lower than the profile's |
| `not_for_this_profile` | The person's layer is for another profile |
| `bases_too_long` | The files `instructions.md` of all bases together are over 8 KiB, in bytes, as they stand and without the headers of the merge |
| `base_twice`, `wrong_kind` | The caller gave two bases of one name, or a layer of the wrong kind |

[`testdata/vectors`](testdata/vectors) holds examples as plain JSON, for libraries in other languages.

## The place

A harness is described by a recipe, a file in the form of [Aviary](https://github.com/iRavenIO/aviary). No name of a harness stands in the code. Beside a recipe may lie a small file `<id>.place.json`:

| Key | Holds |
|---|---|
| `guide_overrides` | Files that make the harness skip its instructions. With one of them nothing is written |
| `guide_override_env` | Variables that do the same. They are read, and nothing acts on them yet |
| `instructions_args` | How the harness takes a file of instructions, with `{file}` |
| `skills_path` | The folder where the harness reads skills. Without it, the one of the recipe's `files.skill` holds |
| `run_args` | How it starts without a person, with `{prompt}` |
| `turns_args`, `turns_needs` | How it takes a limit of turns, with `{turns}`, and with which of the `run_args` it holds the limit |

[`testdata/recipes`](testdata/recipes) holds the recipes of Claude Code and Codex. **No harness was started by a test:** the tests compare files and arguments.

- The report has a line for each part of the profile: `applied`, or `not_applied` with the reason. A limit that nobody holds is `not_applied`, plugins and apps have the reason `needs_library`, and the default and the cases are not for a harness.
- Skills are written with the bytes that were checked. A file may run exactly when it begins with `#!`, whatever it may in the folder of the team. A plan that cannot place the instructions and every skill is refused before the first change, and a new version takes the place of the whole folder of a skill.
- `Write` keeps a list of what it wrote. It replaces and removes only files of that list whose bytes are still its own. When a call is stopped in the middle, the next one removes what it left. Two calls with the same list run one after the other: the second waits up to 10 seconds. The system frees the lock on the file beside the list when a call ends in any way, so that file may stay.
- A recipe and its small file may hold only the lists of arguments in [`place/arguments.go`](place/arguments.go): for the model, the effort, the instructions and the start without a person. So none comes in that could open the sandbox of a harness, widen its rights or skip its questions, whatever a recipe says.

| Code | The reason |
|---|---|
| `recipe_invalid` | The recipe or the small file is not valid, or holds an argument that is not allowed |
| `cannot_apply` | The recipe does not say where the harness reads instructions or skills, the text is over 1 MiB, the instructions would stand in the folder of a skill, the file system does not keep two names of a skill apart, or `--out` is asked for a profile with skills, which a file of instructions cannot carry |
| `no_room` | The text is longer than the file of instructions may be at this place |
| `target_exists` | A file that is not on the list, or a folder, stands where the file should go, or in the folder of a skill |
| `target_changed` | A file of the list was changed by somebody else |
| `target_is_link` | A link stands in the path |
| `override_present` | A file of `guide_overrides` exists |
| `outside_root` | A path is relative, holds `..` or leaves the root |
| `list_invalid` | The list of written files is broken |
| `in_use` | Another call still writes with the same list |

## Why a folder is refused

| Code | The reason |
|---|---|
| `profile_invalid` | A key that is unknown, missing, not allowed or has a wrong value; a missing file, a file that does not belong there or a link in the folder |
| `reserved_key` | One of the keys `knowledge`, `memory` and `role`, or a folder `knowledge` or `memory`: they are kept for later |
| `text_too_long` | The text is over its bound. It is never cut |
| `hidden_character` | A character that a reader does not see: a direction control, a tag, a zero width character, a control character, private use. U+200C and U+200D pass where a script or an emoji needs them, and so do a selector such as U+FE0F after an emoji and the keycaps, such as 1️⃣. The rule is the one of Brokkr, but for a mark at the start of the file and a digit, `#` or `*` with a selector, unless it is U+FE0F and U+20E3 follows; these are refused here |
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
make proof
make bench
```

`make proof` closes the network of a process: with `unshare` on Linux, which must allow a user namespace to everybody, and with `sandbox-exec` on a Mac. `make bench` measures this machine and writes `docs/measurements.md`.

`go test -run '^$' -fuzz FuzzRead -fuzztime 60s ./profile` feeds the reader with chance input.

## Part of Odin

Odin is a back end for AI agents that you run yourself: sign-in, a gateway to models, traces, and encrypted data for each person. Those parts work today. See [odin.iraven.io](https://odin.iraven.io). The charts are in [`asgard`](https://github.com/iRavenIO/asgard).

The parts of Odin have names from the old stories of the North. The Einherjar are the chosen fighters in the hall of Odin.

## Licence

Apache License 2.0. See [LICENSE](LICENSE).
