// Package reviewarchive keeps the review feedback humans give on agents' code
// as JSON files, one per review, for agents that read them to improve tooling.
// Hive Desktop records; agents read the files directly.
package reviewarchive

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/domain/review"
	"github.com/colonyops/hive/internal/platform/git"
	"github.com/colonyops/hive/pkg/atomicfile"
	"github.com/colonyops/hive/pkg/logutils"
)

// MaxDiffBytes caps one archived file diff. The diff is there to show what a
// comment was about, and a generated file can run to megabytes.
const MaxDiffBytes = 256 << 10

const maxTextBytes = 16 << 10

// fileTimeLayout starts every file name, so names sort by time and Prune reads
// a record's age without opening it.
const fileTimeLayout = "20060102T150405Z"

// unknownRepoDir holds records whose session remote names no owner and repo.
const unknownRepoDir = "_unknown"

// Service writes each review to <dir>/<owner>/<repo>/<time>-<id>.json.
type Service struct {
	logger zerolog.Logger
	dir    string
	now    func() time.Time
}

func NewService(logger zerolog.Logger, dir string) *Service {
	return &Service{logger: logutils.Component(logger, "reviewarchive"), dir: dir, now: time.Now}
}

// Dir is the archive's root directory.
func (s *Service) Dir() string { return s.dir }

// Record writes r under a new id, stamped now, and returns the file's path. It
// clips each diff to MaxDiffBytes and each comment and quote to a fixed size.
func (s *Service) Record(_ context.Context, r review.ArchivedReview) (string, error) {
	r.ID = uuid.NewString()
	r.RecordedAt = s.now().UTC().Truncate(time.Second)
	for i := range r.Comments {
		c := &r.Comments[i]
		c.Text, _ = clip(c.Text, maxTextBytes)
		c.Quote, _ = clip(c.Quote, maxTextBytes)
		for j := range c.Replies {
			c.Replies[j].Text, _ = clip(c.Replies[j].Text, maxTextBytes)
		}
	}
	for i := range r.Files {
		var clipped bool
		r.Files[i].Diff, clipped = clip(r.Files[i].Diff, MaxDiffBytes)
		r.Files[i].Clipped = r.Files[i].Clipped || clipped
	}

	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return "", fmt.Errorf("encoding archived review: %w", err)
	}
	dir := filepath.Join(s.dir, repoDir(r.Remote))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("creating review archive directory: %w", err)
	}
	path := filepath.Join(dir, r.RecordedAt.Format(fileTimeLayout)+"-"+r.ID+".json")
	if err := atomicfile.Write(path, append(data, '\n'), 0o600); err != nil {
		return "", fmt.Errorf("writing archived review: %w", err)
	}
	return path, nil
}

func repoDir(remote string) string {
	owner, repo := git.ExtractOwnerRepo(remote)
	if !safeSegment(owner) || !safeSegment(repo) {
		return unknownRepoDir
	}
	return filepath.Join(owner, repo)
}

func safeSegment(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsAny(s, `/\`)
}

// Prune removes every record made before the time and returns how many. It
// touches only files whose names Record writes, so anything else a user keeps
// under the directory stays.
func (s *Service) Prune(_ context.Context, before time.Time) (int, error) {
	removed := 0
	var dirs []string
	err := filepath.WalkDir(s.dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			if path != s.dir {
				dirs = append(dirs, path)
			}
			return nil
		}
		at, ok := recordTime(d.Name())
		if !ok || !at.Before(before) {
			return nil
		}
		if err := os.Remove(path); err != nil {
			return err
		}
		removed++
		return nil
	})
	if removed > 0 {
		// Deepest first, so an owner directory empties after its repos. A
		// directory that still holds anything fails to remove and stays.
		for i := len(dirs) - 1; i >= 0; i-- {
			_ = os.Remove(dirs[i])
		}
		s.logger.Debug().Int("removed", removed).Time("before", before).Msg("pruned archived reviews")
	}
	return removed, err
}

func recordTime(name string) (time.Time, bool) {
	if !strings.HasSuffix(name, ".json") || len(name) < len(fileTimeLayout)+1 || name[len(fileTimeLayout)] != '-' {
		return time.Time{}, false
	}
	at, err := time.Parse(fileTimeLayout, name[:len(fileTimeLayout)])
	return at, err == nil
}

// clip cuts s to at most max bytes on a line boundary when one is near, so a
// clipped diff still reads as whole lines.
func clip(s string, max int) (string, bool) {
	if len(s) <= max {
		return s, false
	}
	cut := s[:max]
	for i := len(cut) - 1; i >= max/2; i-- {
		if cut[i] == '\n' {
			return cut[:i+1], true
		}
	}
	for len(cut) > 0 {
		if r, size := utf8.DecodeLastRuneInString(cut); r != utf8.RuneError || size > 1 {
			break
		}
		cut = cut[:len(cut)-1]
	}
	return cut, true
}
