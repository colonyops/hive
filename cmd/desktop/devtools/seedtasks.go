package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/config"
	"github.com/colonyops/hive/internal/domain/hc"
	"github.com/colonyops/hive/internal/hive"
	tmuxexec "github.com/colonyops/hive/internal/platform/tmux/exec"
	"github.com/colonyops/hive/pkg/executil"
)

// seedTask is one fixture item. Ref names it for Blockers; Session is an
// agent session id that no session row backs, which the Tasks view shows as
// an ended session.
type seedTask struct {
	Ref      string
	Title    string
	Desc     string
	Tags     []string
	Status   hc.Status
	Session  string
	Blockers []string
	Comments []string
	Children []seedTask
}

type seedEpic struct {
	RepoKey string
	Root    seedTask
}

// The repo keys name no real repository, so the fixture never mixes with
// tasks an agent files against a checkout.
var seedEpics = []seedEpic{
	{RepoKey: "example/web", Root: seedTask{
		Title:   "Checkout redesign",
		Desc:    "Rebuild the checkout flow on the new design system.",
		Tags:    []string{"orchestrator", "frontend"},
		Status:  hc.StatusInProgress,
		Session: "seed-orchestrator",
		Comments: []string{
			"Split into cart, payment, and tests. Workers claim from here.",
			"CHECKPOINT: cart summary is in review; payment waits on it.",
		},
		Children: []seedTask{
			{Ref: "cart", Title: "Build cart summary", Tags: []string{"frontend"}, Status: hc.StatusInProgress, Session: "seed-worker-1"},
			{Title: "Payment form validation", Tags: []string{"frontend"}, Blockers: []string{"cart"}},
			{Title: "End-to-end checkout tests", Tags: []string{"tests"}, Children: []seedTask{
				{Title: "Happy path", Tags: []string{"tests"}},
				{Title: "Declined card", Tags: []string{"tests"}, Status: hc.StatusDone},
			}},
			{Title: "Remove legacy cart", Status: hc.StatusDone, Session: "seed-worker-1"},
		},
	}},
	{RepoKey: "example/web", Root: seedTask{
		Title: "Docs refresh",
		Tags:  []string{"docs"},
		Children: []seedTask{
			{Title: "Update the install guide", Tags: []string{"docs"}},
			{Title: "New screenshots", Tags: []string{"docs"}, Status: hc.StatusCancelled},
		},
	}},
	{RepoKey: "example/api", Root: seedTask{
		Title:   "Rate limiting",
		Desc:    "Limit requests per tenant before the public launch.",
		Tags:    []string{"orchestrator", "backend"},
		Session: "seed-orchestrator",
		Children: []seedTask{
			{Ref: "bucket", Title: "Token bucket middleware", Tags: []string{"backend"}, Status: hc.StatusInProgress, Session: "seed-worker-2"},
			{Title: "Per-tenant limit config", Tags: []string{"backend"}, Blockers: []string{"bucket"}},
			{Title: "Load test the limiter", Tags: []string{"tests", "backend"}, Blockers: []string{"bucket"}},
		},
	}},
	{RepoKey: "example/api", Root: seedTask{
		Title:  "Upgrade the Go toolchain",
		Tags:   []string{"chore"},
		Status: hc.StatusDone,
		Children: []seedTask{
			{Title: "Bump go.mod", Status: hc.StatusDone},
			{Title: "Fix new vet findings", Status: hc.StatusDone},
		},
	}},
}

// seedTasks fills this instance's hive.db with seedEpics. It does nothing
// when the fixture repos already hold an item, so a rerun never duplicates
// the tree.
func (d *devtools) seedTasks(ctx context.Context) error {
	hiveDataDir := filepath.Join(d.instanceDir, "hive")
	if err := os.MkdirAll(hiveDataDir, 0o755); err != nil {
		return err
	}
	// No config file and no environment: the seed must not pick up the
	// developer's installed hive config or HIVE_DATA_DIR.
	cfg, err := config.LoadFromEnv("", hiveDataDir, func(string) string { return "" })
	if err != nil {
		return fmt.Errorf("load development hive config: %w", err)
	}
	runtime, err := hive.StartRuntime(ctx, cfg, hive.RuntimeOptions{Ports: hive.Ports{
		Executor: &executil.RealExecutor{},
		Mux:      tmuxexec.NewDefault(zerolog.Nop()),
		DataDir:  hiveDataDir,
		Logger:   zerolog.Nop(),
	}})
	if err != nil {
		return fmt.Errorf("open development hive.db: %w", err)
	}
	defer func() { _ = runtime.Close() }()
	service := runtime.Engine().HC()

	for _, repoKey := range []string{"example/web", "example/api"} {
		existing, err := service.ListItems(ctx, hc.ListFilter{RepoKey: repoKey})
		if err != nil {
			return fmt.Errorf("list seeded tasks: %w", err)
		}
		if len(existing) > 0 {
			d.logger.Info().Str("repo", repoKey).Msg("development tasks already seeded; skipping")
			return nil
		}
	}

	refs := map[string]string{}
	type pendingBlocker struct{ blocked, ref string }
	var blockers []pendingBlocker
	var statuses []func() error

	var create func(repoKey, parentID string, itemType hc.ItemType, task seedTask) error
	create = func(repoKey, parentID string, itemType hc.ItemType, task seedTask) error {
		item, err := service.CreateItem(ctx, repoKey, hc.CreateItemInput{
			Title:     task.Title,
			Desc:      task.Desc,
			Type:      itemType,
			ParentID:  parentID,
			SessionID: task.Session,
			Tags:      task.Tags,
		})
		if err != nil {
			return fmt.Errorf("create %q: %w", task.Title, err)
		}
		if task.Ref != "" {
			refs[task.Ref] = item.ID
		}
		for _, ref := range task.Blockers {
			blockers = append(blockers, pendingBlocker{blocked: item.ID, ref: ref})
		}
		for _, message := range task.Comments {
			if _, err := service.AddComment(ctx, item.ID, message); err != nil {
				return fmt.Errorf("comment on %q: %w", task.Title, err)
			}
		}
		for _, child := range task.Children {
			if err := create(repoKey, item.ID, hc.ItemTypeTask, child); err != nil {
				return err
			}
		}
		// Statuses land after the whole tree exists, children before their
		// parent: a terminal status on an epic cascades to its open children.
		if task.Status != "" && task.Status != hc.StatusOpen {
			status := task.Status
			statuses = append(statuses, func() error {
				_, err := service.UpdateItem(ctx, item.ID, hc.ItemUpdate{Status: &status})
				return err
			})
		}
		return nil
	}

	for _, epic := range seedEpics {
		if err := create(epic.RepoKey, "", hc.ItemTypeEpic, epic.Root); err != nil {
			return err
		}
	}
	for _, blocker := range blockers {
		if err := service.AddBlocker(ctx, refs[blocker.ref], blocker.blocked); err != nil {
			return fmt.Errorf("add blocker %q: %w", blocker.ref, err)
		}
	}
	for _, apply := range statuses {
		if err := apply(); err != nil {
			return fmt.Errorf("set seeded status: %w", err)
		}
	}
	d.logger.Info().Int("epics", len(seedEpics)).Msg("seeded development tasks")
	return nil
}
