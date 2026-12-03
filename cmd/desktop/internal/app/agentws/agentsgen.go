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

	"github.com/colonyops/hive/pkg/atomicfile"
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

// agentsGenToken matches a whitespace-delimited @AGENTS.gen.md or
// @./AGENTS.gen.md token on one line.
var agentsGenToken = regexp.MustCompile(`(^|\s)@(\./)?AGENTS\.gen\.md(\s|$)`)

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

// generateAgentsFiles writes AGENTS.gen.md, makes AGENTS.md import it, and
// derives CLAUDE.md from AGENTS.md
// (ADR the-generated-agents-file-carries-a-workspace-s-context). The import
// line is the only edit Hive makes to the authored AGENTS.md. When that edit
// fails, the import goes on the end of CLAUDE.md instead, so Claude still
// reaches the context. A missing AGENTS.md is not recreated and leaves
// CLAUDE.md as the bare import, unless AGENTS.md is only evicted to an iCloud
// placeholder: replacing CLAUDE.md then would turn a recoverable state into
// data loss the user cannot see (spec §4.4), so this reports a problem and
// leaves CLAUDE.md as it is.
func generateAgentsFiles(dir string, ws Workspace) (problem string, err error) {
	gen, err := renderAgentsGen(ws)
	if err != nil {
		return "", err
	}
	if err := writeIfDifferent(filepath.Join(dir, agentsGenFileName), gen); err != nil {
		return "", err
	}

	agentsPath := filepath.Join(dir, agentsFileName)
	claudePath := filepath.Join(dir, claudeFileName)
	agents, err := os.ReadFile(agentsPath)
	switch {
	case err == nil:
		if !importsAgentsGen(agents) {
			withImport := insertAgentsGenImport(agents)
			if err := writeAuthoredFile(agentsPath, withImport); err != nil {
				problem = fmt.Sprintf("could not add %s to AGENTS.md (%v); only Claude reads this workspace's context", agentsGenImport, err)
				withImport = appendAgentsGenImport(agents)
			}
			agents = withImport
		}
		return problem, writeIfDifferent(claudePath, agents)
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

// writeAuthoredFile replaces an authored file atomically and keeps its mode.
func writeAuthoredFile(path string, data []byte) error {
	info, err := os.Stat(path)
	if err != nil {
		return err
	}
	return atomicfile.Write(path, data, info.Mode().Perm())
}

// importsAgentsGen reports whether agents has the import where Claude Code
// resolves it: outside fenced code blocks.
func importsAgentsGen(agents []byte) bool {
	inFence := false
	for line := range strings.SplitSeq(string(agents), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, "~~~") {
			inFence = !inFence
			continue
		}
		if !inFence && agentsGenToken.MatchString(line) {
			return true
		}
	}
	return false
}

// insertAgentsGenImport puts the import under the file's title when its first
// line is one, and at the top otherwise.
func insertAgentsGenImport(agents []byte) []byte {
	text := string(agents)
	if first, rest, _ := strings.Cut(text, "\n"); strings.HasPrefix(first, "# ") {
		out := first + "\n\n" + agentsGenImport + "\n"
		if rest = strings.TrimLeft(rest, "\n"); rest != "" {
			out += "\n" + rest
		}
		return []byte(out)
	}
	if strings.TrimSpace(text) == "" {
		return []byte(agentsGenImport + "\n")
	}
	return []byte(agentsGenImport + "\n\n" + text)
}

func appendAgentsGenImport(agents []byte) []byte {
	out := bytes.TrimRight(agents, "\n")
	if len(out) > 0 {
		out = append(out, "\n\n"...)
	}
	return append(out, agentsGenImport+"\n"...)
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
