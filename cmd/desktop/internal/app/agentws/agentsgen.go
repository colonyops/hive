package agentws

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"text/template"
)

const (
	agentsFileName    = "AGENTS.md"
	agentsGenFileName = "AGENTS.gen.md"
	claudeFileName    = "CLAUDE.md"
	agentsGenImport   = "@" + agentsGenFileName
)

//go:embed templates/AGENTS.gen.md.tmpl
var agentsGenSource string

var agentsGenTemplate = template.Must(template.New(agentsGenFileName).Option("missingkey=error").Parse(agentsGenSource))

// importsAgentsGen matches the import anywhere Claude Code would resolve it:
// a whitespace-delimited @AGENTS.gen.md or @./AGENTS.gen.md token.
var importsAgentsGen = regexp.MustCompile(`(?m)(^|\s)@(\./)?AGENTS\.gen\.md(\s|$)`)

// renderAgentsGen renders AGENTS.gen.md: Hive's framing, then the manifest's
// context at the end. Context is template data, never parsed as a template,
// so a {{ typed into it is written as-is.
func renderAgentsGen(ws Workspace) ([]byte, error) {
	var buf bytes.Buffer
	err := agentsGenTemplate.Execute(&buf, struct{ Name, Context string }{
		Name:    ws.Name,
		Context: trimContext(ws.Context),
	})
	if err != nil {
		return nil, fmt.Errorf("agentws: render %s: %w", agentsGenFileName, err)
	}
	return buf.Bytes(), nil
}

// generateAgentsFiles writes AGENTS.gen.md and derives CLAUDE.md from
// AGENTS.md. AGENTS.md is authored and Hive never writes it
// (ADR the-generated-agents-file-carries-a-workspace-s-context): when it does
// not import AGENTS.gen.md, the import goes on the end of CLAUDE.md instead,
// so a workspace created before the generated file existed still reaches it.
// A missing AGENTS.md leaves CLAUDE.md as the bare import, unless AGENTS.md is
// only evicted to an iCloud placeholder: replacing CLAUDE.md then would turn
// a recoverable state into data loss the user cannot see (spec §4.4), so this
// reports a problem and leaves CLAUDE.md as it is.
func generateAgentsFiles(dir string, ws Workspace) (problem string, err error) {
	gen, err := renderAgentsGen(ws)
	if err != nil {
		return "", err
	}
	if err := writeIfDifferent(filepath.Join(dir, agentsGenFileName), gen); err != nil {
		return "", err
	}

	claudePath := filepath.Join(dir, claudeFileName)
	agents, err := os.ReadFile(filepath.Join(dir, agentsFileName))
	switch {
	case err == nil:
		if err := writeIfDifferent(claudePath, claudeMD(agents)); err != nil {
			return "", err
		}
		return unreferencedContextProblem(ws, agents), nil
	case !errors.Is(err, os.ErrNotExist):
		return "", fmt.Errorf("agentws: read %s: %w", agentsFileName, err)
	}

	evicted, err := fileExists(filepath.Join(dir, "."+agentsFileName+".icloud"))
	if err != nil {
		return "", fmt.Errorf("agentws: stat .%s.icloud: %w", agentsFileName, err)
	}
	if evicted {
		return "AGENTS.md is evicted to iCloud and cannot be read; CLAUDE.md was left untouched", nil
	}
	return "", writeIfDifferent(claudePath, []byte(agentsGenImport+"\n"))
}

// unreferencedContextProblem reports a context that only Claude can reach:
// CLAUDE.md always imports AGENTS.gen.md, but an agent that reads AGENTS.md
// directly finds it only if AGENTS.md names it, and a scaffold from before
// AGENTS.gen.md existed does not.
func unreferencedContextProblem(ws Workspace, agents []byte) string {
	if trimContext(ws.Context) == "" || bytes.Contains(agents, []byte(agentsGenFileName)) {
		return ""
	}
	return "AGENTS.md does not mention AGENTS.gen.md, so only Claude reads this workspace's context. " +
		"Add the line \"Read AGENTS.gen.md as well.\" to AGENTS.md for codex, pi and other agents."
}

// trimContext drops trailing whitespace and leading blank lines but keeps the
// first line's indentation, which can carry Markdown meaning (a code block).
func trimContext(context string) string {
	context = strings.TrimRight(context, " \t\r\n")
	for {
		line, rest, ok := strings.Cut(context, "\n")
		if !ok || strings.TrimSpace(line) != "" {
			return context
		}
		context = rest
	}
}

func claudeMD(agents []byte) []byte {
	if importsAgentsGen.Match(agents) {
		return agents
	}
	out := bytes.TrimRight(agents, "\n")
	if len(out) > 0 {
		out = append(out, "\n\n"...)
	}
	return append(out, agentsGenImport+"\n"...)
}
