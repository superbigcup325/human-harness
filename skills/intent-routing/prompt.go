package intentrouting

import _ "embed"

// Prompt is the embedded, reviewed workflow contract, not user-supplied text.
//
//go:embed SKILL.md
var Prompt string
