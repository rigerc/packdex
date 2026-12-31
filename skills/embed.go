// Package skills embeds the generated agent skill, so that packdex repo can
// write it into a workspace.
package skills

import "embed"

// Packdex holds the skill below its folder, packdex. scripts/skill.sh replaces
// that folder as a whole, so nothing else belongs in it.
//
//go:embed all:packdex
var Packdex embed.FS
