package chats

import "github.com/colonyops/hive/internal/config"

// ProfileCommands are the full command lines of the hive config's agent
// profiles, which the workspace presets offer.
func ProfileCommands(cfg *config.Config) map[string]string {
	commands := make(map[string]string, len(cfg.Agents.Profiles))
	for key, profile := range cfg.Agents.Profiles {
		line := profile.CommandOrDefault(key)
		if flags := profile.ShellFlags(); flags != "" {
			line += " " + flags
		}
		commands[key] = line
	}
	return commands
}
