package agentws

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

const externalFileName = "external-workspaces.yml"

const externalHeader = `# Agent workspaces that live outside this root, registered with "Add existing
# workspace". Hive reads each one's agent-workspace.yaml and launches chats in
# it, but never writes into the directory: its agent setup is managed there.
`

var (
	// ErrExternalNoManifest reports a directory registered, or about to be,
	// without an agent-workspace.yaml.
	ErrExternalNoManifest = errors.New("agentws: the directory has no agent-workspace.yaml")
	// ErrExternalInRoot reports a path that is already a workspace under the root.
	ErrExternalInRoot = errors.New("agentws: the directory is inside the workspace root")
	// ErrExternalExists reports a path that is already registered.
	ErrExternalExists = errors.New("agentws: the directory is already registered")
)

type externalFile struct {
	Workspaces []string `yaml:"workspaces"`
}

// ExternalID is the workspace id an external path is addressed by. Session and
// schedule records store it, so it derives from the path alone: the same path
// registered again keeps its chat history. The hash keeps two repos that both
// name their directory "hive" apart.
func ExternalID(path string) string {
	sum := sha256.Sum256([]byte(path))
	return filepath.Base(path) + "~" + hex.EncodeToString(sum[:4])
}

// LoadExternal reads the registered paths. A missing file is an empty list.
func LoadExternal(root string) ([]string, error) {
	raw, err := os.ReadFile(filepath.Join(root, externalFileName))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", externalFileName, err)
	}
	var f externalFile
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&f); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", externalFileName, err)
	}
	// A hand edit can spell one directory two ways (a trailing slash, a
	// ".."); each spelling would hash to its own id and run its schedules twice.
	paths := make([]string, 0, len(f.Workspaces))
	for _, path := range f.Workspaces {
		if !filepath.IsAbs(path) {
			return nil, fmt.Errorf("%s: %q is not an absolute path", externalFileName, path)
		}
		if path = filepath.Clean(path); !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}
	return paths, nil
}

// AddExternal registers path and returns its id. The directory must already
// hold an agent-workspace.yaml: Hive does not author one into a directory it
// will not write to again.
func AddExternal(root, path string) (string, error) {
	path = strings.TrimSpace(path)
	if !filepath.IsAbs(path) {
		return "", fmt.Errorf("agentws: %q is not an absolute path", path)
	}
	path = filepath.Clean(path)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("agentws: %w", err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("agentws: %s is not a directory", path)
	}
	if _, err := os.Stat(filepath.Join(path, manifestFileName)); err != nil {
		return "", fmt.Errorf("%w: %s", ErrExternalNoManifest, path)
	}
	if inRoot(root, path) {
		return "", fmt.Errorf("%w: %s", ErrExternalInRoot, path)
	}

	paths, err := LoadExternal(root)
	if err != nil {
		return "", err
	}
	if slices.Contains(paths, path) {
		return "", fmt.Errorf("%w: %s", ErrExternalExists, path)
	}
	if err := writeExternal(root, append(paths, path)); err != nil {
		return "", err
	}
	return ExternalID(path), nil
}

// RemoveExternal unregisters the path whose id is id. The directory is not
// touched.
func RemoveExternal(root, id string) error {
	paths, err := LoadExternal(root)
	if err != nil {
		return err
	}
	kept := slices.DeleteFunc(slices.Clone(paths), func(path string) bool { return ExternalID(path) == id })
	if len(kept) == len(paths) {
		return fmt.Errorf("agentws: no external workspace %q: %w", id, os.ErrNotExist)
	}
	return writeExternal(root, kept)
}

func writeExternal(root string, paths []string) error {
	body, err := yaml.Marshal(externalFile{Workspaces: paths})
	if err != nil {
		return fmt.Errorf("%s: encode: %w", externalFileName, err)
	}
	if err := writeFileAtomic(filepath.Join(root, externalFileName), append([]byte(externalHeader), body...)); err != nil {
		return fmt.Errorf("%s: %w", externalFileName, err)
	}
	return nil
}

// inRoot compares resolved paths because macOS roots often sit behind a
// symlink (/var -> /private/var), and a workspace under the root registered
// as external would show up twice.
func inRoot(root, path string) bool {
	if resolved, err := filepath.EvalSymlinks(root); err == nil {
		root = resolved
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}
