// Copied from https://github.com/iRavenIO/brokkr at commit 911fd3d7743e, internal/kinds/instructions.go. A difference is a
// fault here.

package skills

import "strings"

// instructions are the files that an agent reads as standing instructions, some as soon as it touches another file
// of the folder. Names are in small letters. An entry that ends in "/" is a folder with any file in it; a "*" stands
// for the start of a file name, at any depth below the folder before it.
var instructions = []string{
	// https://code.claude.com/docs/en/memory
	"claude.md",
	"claude.local.md",
	// https://learn.chatgpt.com/docs/agent-configuration/agents-md
	"agents.md",
	"agents.override.md",
	// https://geminicli.com/docs/cli/gemini-md/
	"gemini.md",
	// https://cursor.com/docs/rules
	".cursorrules",
	// https://docs.devin.ai/desktop/cascade/memories
	".windsurfrules",
	".windsurf/",
	".devin/",
	// https://docs.github.com/en/copilot/how-tos/configure-custom-instructions/add-repository-instructions
	".github/copilot-instructions.md",
	".github/instructions/*.instructions.md",
}

// isInstructions takes the parts of a path from foldedParts.
func isInstructions(parts []string) bool {
	place := "/" + strings.Join(parts, "/")
	for _, name := range instructions {
		folder, ending, open := strings.Cut(name, "*")
		switch {
		case open:
			if strings.Contains(place, "/"+folder) && strings.HasSuffix(place, ending) {
				return true
			}
		case strings.HasSuffix(name, "/"):
			if strings.Contains(place, "/"+name) {
				return true
			}
		case strings.HasSuffix(place, "/"+name):
			return true
		}
	}
	return false
}
