package app

import "github.com/colonyops/hive/internal/hive/chats"

// SkillsService is the shipped skills rendered against this install.
type SkillsService = chats.PromptSkills

func newSkillsService(p *PromptsService) *SkillsService {
	return &chats.PromptSkills{Env: p.env}
}
