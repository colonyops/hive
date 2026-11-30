package chats

import (
	"context"
	"os"

	"github.com/colonyops/hive/internal/hive/chats/agentws"
	"github.com/colonyops/hive/internal/hive/pipeline/store/stores"
	"github.com/colonyops/hive/internal/ops"
)

// Backend is what a window needs from the chats of one host: this machine's
// Service, or a server's over its daemon (daemonclient.Client.Chats). Every
// view and id it answers is the host's own; the caller qualifies them with a
// server name.
//
// The local-only verbs stay off it: the first-run chat, inbox launches and
// the browser-storage pin import belong to this machine.
type Backend interface { //nolint:interfacebloat // the whole surface of one host, as sessionapi.API is; chatwire carries it method by method
	RootProblem(ctx context.Context) string
	List(ctx context.Context) ([]WorkspaceView, error)
	Open(ctx context.Context, dir string) (OpenResult, error)
	Presets(ctx context.Context) []agentws.Preset
	CreateWorkspace(ctx context.Context, req WorkspaceEdit) (WorkspaceView, error)
	UpdateWorkspace(ctx context.Context, req WorkspaceEdit) (WorkspaceView, error)
	DeleteWorkspace(ctx context.Context, dir string) error
	EditPaths(ctx context.Context, dir string) (EditPaths, error)

	MCPCatalogue(ctx context.Context) []MCPCatalogueItem
	ImportMCPServers(ctx context.Context, raw string) ([]string, error)
	RemoveMCPServer(ctx context.Context, id string) error
	SkillLibrary(ctx context.Context) SkillLibrary

	Sessions(ctx context.Context, dir string) ([]SessionView, error)
	AllSessions(ctx context.Context) ([]SessionView, error)
	ListChats(ctx context.Context, workspace string) ([]SessionView, error)
	Chat(ctx context.Context, id string) (SessionView, error)
	CreateChat(ctx context.Context, req CreateChat) (SessionView, error)
	StartSession(ctx context.Context, req StartSession) (SessionView, error)
	ResumeSession(ctx context.Context, id string) (SessionView, error)
	SessionLive(ctx context.Context, id string) (bool, error)
	CloseSession(ctx context.Context, id string) (bool, error)
	RenameSession(ctx context.Context, id, name string) (SessionView, error)
	DeleteSession(ctx context.Context, id string) error
	PinChat(ctx context.Context, id string, pinned bool) (SessionView, error)

	PutSchedule(ctx context.Context, dir string, patch SchedulePatch) (ScheduleView, error)
	RemoveSchedule(ctx context.Context, dir, id string) error
	ScheduleList(ctx context.Context, workspace string) ([]ScheduleView, error)
	ScheduleRunNow(ctx context.Context, workspace, id string) (RunView, error)
	ScheduleRuns(ctx context.Context, workspace, id string, limit int) ([]RunView, error)
	SchedulePreview(ctx context.Context, req PreviewRequest) (PreviewView, error)
}

// SkillLibrary is SkillPackages as one value, so it can cross a wire.
type SkillLibrary struct {
	Packages []SkillPackageItem `json:"packages"`
	Names    []SkillNameItem    `json:"names"`
	Problem  string             `json:"problem"`
}

// EditPaths are the absolute paths an editor opens for a workspace and for
// the skill library, on the host that owns them.
type EditPaths struct {
	// Workspace is empty when no workspace was asked for.
	Workspace    string `json:"workspace"`
	SkillLibrary string `json:"skillLibrary"`
	SharedSkills string `json:"sharedSkills"`
}

// LocalBackend is the Backend of this machine's chats.
type LocalBackend struct {
	*Service
	Schedules *Schedules
}

var _ Backend = LocalBackend{}

func (b LocalBackend) SkillLibrary(ctx context.Context) SkillLibrary {
	packages, names, problem := b.SkillPackages(ctx)
	return SkillLibrary{Packages: packages, Names: names, Problem: problem}
}

func (b LocalBackend) ScheduleList(ctx context.Context, workspace string) ([]ScheduleView, error) {
	return b.Schedules.List(ctx, workspace)
}

func (b LocalBackend) ScheduleRunNow(ctx context.Context, workspace, id string) (RunView, error) {
	return b.Schedules.RunNow(ctx, workspace, id)
}

func (b LocalBackend) ScheduleRuns(ctx context.Context, workspace, id string, limit int) ([]RunView, error) {
	return b.Schedules.Runs(ctx, workspace, id, limit)
}

func (b LocalBackend) SchedulePreview(ctx context.Context, req PreviewRequest) (PreviewView, error) {
	return b.Schedules.Preview(ctx, req)
}

// Chat is one chat's view.
func (s *Service) Chat(ctx context.Context, id string) (SessionView, error) {
	rec, err := s.Get(ctx, id)
	if err != nil {
		return SessionView{}, err
	}
	return s.sessionViews(ctx, []stores.AgentSession{rec})[0], nil
}

// EditPaths resolves dir, when given, as WorkspaceDir does. It seeds
// skills.yml and creates the shared skills directory when either is missing:
// a user who deleted them must still be able to open them and put a skill
// back.
func (s *Service) EditPaths(_ context.Context, dir string) (EditPaths, error) {
	var paths EditPaths
	if dir != "" {
		workspace, err := s.WorkspaceDir(dir)
		if err != nil {
			return EditPaths{}, err
		}
		paths.Workspace = workspace
	}
	root := s.store.Root()
	if err := agentws.SeedDefaultsIfMissing(root); err != nil {
		return EditPaths{}, wrap(err, ops.KindInternal, "seeding skills.yml")
	}
	paths.SharedSkills = agentws.SharedSkillsDir(root)
	if err := os.MkdirAll(paths.SharedSkills, 0o700); err != nil {
		return EditPaths{}, wrap(err, ops.KindInternal, "creating %s", paths.SharedSkills)
	}
	paths.SkillLibrary = agentws.SkillLibraryPath(root)
	return paths, nil
}
