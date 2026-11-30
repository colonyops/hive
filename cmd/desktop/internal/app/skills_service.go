package app

import "github.com/colonyops/hive/internal/hive/chats"

// SkillsService is the shipped skills rendered against this install.
type SkillsService struct {
	chats.PromptSkills
}

func newSkillsService(p *PromptsService) *SkillsService {
	return &SkillsService{PromptSkills: chats.PromptSkills{Env: p.env}}
}
