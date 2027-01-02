package skills

import _ "embed"

// CosSkill is the embedded /cos SKILL.md instruction file.
//
//go:embed cos/SKILL.md
var CosSkill []byte

// CosWebSkill is the embedded /cos-web SKILL.md instruction file.
//
//go:embed cos-web/SKILL.md
var CosWebSkill []byte
