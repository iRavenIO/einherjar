// Copied from https://github.com/iRavenIO/brokkr at commit 911fd3d7743e, internal/kinds/skill_fields.go. A difference is a
// fault here.

package skills

// The fields that the head of SKILL.md may hold. A field on neither list is refused. The lists were written from:
//
//   - https://agentskills.io/specification
//   - https://code.claude.com/docs/en/skills
//   - https://learn.chatgpt.com/docs/build-skills (Codex, which names no field beyond the specification)

// wordFields run something, let something run without a question, or change how the skill runs.
var wordFields = append([]string{"allowed-tools", "hooks"}, runFields...)

var runFields = []string{"agent", "background", "context", "effort", "model", "shell"}

// quietFields run nothing and open nothing: they say what the skill is, when it is shown or chosen, or what it
// gives up.
var quietFields = []string{
	"argument-hint",
	"arguments",
	"compatibility",
	"description",
	"disable-model-invocation",
	"disallowed-tools",
	"license",
	"metadata",
	"name",
	"paths",
	"user-invocable",
	"when_to_use",
}
