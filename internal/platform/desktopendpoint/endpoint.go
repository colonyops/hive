// Package desktopendpoint records where a running Hive Desktop serves its
// loopback HTTP server, so the hive CLI can find it without configuration.
package desktopendpoint

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/colonyops/hive/pkg/atomicfile"
)

// ErrNotRunning means no endpoint file exists: Hive Desktop is not running, or
// it has not started its HTTP server yet.
var ErrNotRunning = errors.New("hive desktop is not running")

// Endpoint is the content of the endpoint file.
type Endpoint struct {
	// URL is the base URL of the loopback server, without a trailing path.
	URL       string    `json:"url"`
	PID       int       `json:"pid"`
	StartedAt time.Time `json:"startedAt"`
	// Token is the bearer token of the desktop's token-guarded MCP servers. It
	// changes on every run. The file is 0600 so that only the user's own
	// processes can read it: a web page can reach the loopback port, but it
	// cannot read this file.
	Token string `json:"token,omitempty"`
	// Pipeline is how this desktop runs the inbox pipeline. PipelineOwner
	// takes the pipeline lock whenever it is free. A desktop from before the
	// lock writes no value, and a daemon then never takes the pipeline while
	// that desktop runs.
	Pipeline string `json:"pipeline,omitempty"`
}

const (
	// PipelineOwner is a desktop that runs the pipeline when it holds the
	// lock.
	PipelineOwner = "owner"
	// PipelineClient is a desktop that left the pipeline to the hive daemon.
	// It takes the lock only when the daemon lets go of it.
	PipelineClient = "client"
)

// HoldsPipelineWithoutLock reports a live desktop that runs the pipeline
// without the pipeline lock: one from before the lock, which wrote no
// Pipeline field.
func (e Endpoint) HoldsPipelineWithoutLock() bool {
	return e.Pipeline == "" && e.PID > 0 && processAlive(e.PID)
}

// Path returns the endpoint file path under the hive data directory.
func Path(dataDir string) string {
	return filepath.Join(dataDir, "desktop", "endpoint.json")
}

// Write stores e atomically, so a concurrent Read sees the old file or the new
// one and never a partial write.
func Write(dataDir string, e Endpoint) error {
	path := Path(dataDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("create endpoint directory: %w", err)
	}
	data, err := json.Marshal(e)
	if err != nil {
		return fmt.Errorf("encode endpoint: %w", err)
	}
	if err := atomicfile.Write(path, data, 0o600); err != nil {
		return fmt.Errorf("write endpoint: %w", err)
	}
	return nil
}

// Remove deletes the endpoint file. A missing file is not an error.
func Remove(dataDir string) error {
	if err := os.Remove(Path(dataDir)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove endpoint: %w", err)
	}
	return nil
}

// Read loads the endpoint file. It returns an error wrapping ErrNotRunning
// when the file is missing. It does not check that the PID is alive: a file
// left by a crash surfaces as a connection error to the caller.
func Read(dataDir string) (Endpoint, error) {
	data, err := os.ReadFile(Path(dataDir))
	if errors.Is(err, fs.ErrNotExist) {
		return Endpoint{}, fmt.Errorf("%w: no %s", ErrNotRunning, Path(dataDir))
	}
	if err != nil {
		return Endpoint{}, fmt.Errorf("read endpoint: %w", err)
	}
	var e Endpoint
	if err := json.Unmarshal(data, &e); err != nil {
		return Endpoint{}, fmt.Errorf("parse %s: %w", Path(dataDir), err)
	}
	if e.URL == "" {
		return Endpoint{}, fmt.Errorf("parse %s: url is empty", Path(dataDir))
	}
	return e, nil
}
