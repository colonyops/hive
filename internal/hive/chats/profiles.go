package chats

import "github.com/colonyops/hive/internal/config"

// ProfileCommands are the full command lines of the hive config's agent
// profiles, flags included, for workspace presets and peer agent windows.
// Flags cross because a preset is seeded into the manifest once, where the
// user reads and edits it, and workspace launches never read this map, so a
// hive config edit cannot change what an existing workspace runs (ADR
// the-workspace-command-is-a-template).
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
