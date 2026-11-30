package chatapi

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	chatsvc "github.com/colonyops/hive/internal/hive/chats"
	"github.com/colonyops/hive/internal/ops"
	"github.com/colonyops/hive/internal/ops/chats"
	"github.com/colonyops/hive/internal/ops/workspaces"
)

// NewLocal serves the chats this process runs.
func NewLocal(svc *chatsvc.Service, schedules *chatsvc.Schedules) API {
	return local{svc: svc, schedules: schedules}
}

type local struct {
	svc       *chatsvc.Service
	schedules *chatsvc.Schedules
}

// refusal gives a chats refusal the ops kind it already carries, keeping the
// cause in the message: a chats message is written as a context prefix
// ("launching session x"), so without the cause it says nothing about why.
// Any other error is left for the mount's own mapping.
func refusal(err error) error {
	if e, ok := errors.AsType[*chatsvc.Error](err); ok {
		return ops.Wrap(e.Kind, err, "%s", err.Error())
	}
	return err
}

func answer[T any](v T, err error) (T, error) {
	if err != nil {
		var zero T
		return zero, refusal(err)
	}
	return v, nil
}

func chatOf(v chatsvc.SessionView) Chat {
	return Chat{
		ID: v.ID, Workspace: v.Workspace, Name: v.Name, Agent: v.Agent, Slug: v.Slug,
		Running: v.TerminalID != "", PinnedAt: v.PinnedAt, Notice: v.Notice,
	}
}

func (l local) ChatList(ctx context.Context, in chats.ChatListIn) (Chats, error) {
	views, err := l.svc.ListChats(ctx, l.workspaceDir(in.Workspace))
	if err != nil {
		return Chats{}, refusal(err)
	}
	out := Chats{Chats: make([]Chat, 0, len(views))}
	for _, v := range views {
		out.Chats = append(out.Chats, chatOf(v))
	}
	return out, nil
}

func (l local) ChatCreate(ctx context.Context, in chats.ChatCreateIn) (Chat, error) {
	view, err := l.svc.CreateChat(ctx, chatsvc.CreateChat{
		Workspace: l.workspaceDir(in.Workspace), Name: in.Name, Prompt: in.Prompt, PinToCode: in.PinToCode,
	})
	return answer(chatOf(view), err)
}

func (l local) ChatStart(ctx context.Context, in chats.ChatIn) (Chat, error) {
	view, err := l.svc.ResumeSession(ctx, in.ID)
	return answer(chatOf(view), err)
}

func (l local) ChatClose(ctx context.Context, in chats.ChatIn) (ChatClosed, error) {
	closed, err := l.svc.CloseSession(ctx, in.ID)
	return answer(ChatClosed{ID: in.ID, Closed: closed}, err)
}

func (l local) ChatDelete(ctx context.Context, in chats.ChatIn) (ChatDeleted, error) {
	err := l.svc.DeleteSession(ctx, in.ID)
	return answer(ChatDeleted{ID: in.ID, Deleted: true}, err)
}

func (l local) ChatEnd(ctx context.Context, in chats.ChatEndIn) (ChatEnding, error) {
	ending, err := l.svc.EndOwnSession(ctx, in.Token)
	return answer(ChatEnding{ID: ending.Session.ID, EndsAt: ending.EndsAt}, err)
}

func (l local) ChatPinPut(ctx context.Context, in chats.ChatIn) (Chat, error) {
	view, err := l.svc.PinChat(ctx, in.ID, true)
	return answer(chatOf(view), err)
}

func (l local) ChatPinDelete(ctx context.Context, in chats.ChatIn) (Chat, error) {
	view, err := l.svc.PinChat(ctx, in.ID, false)
	return answer(chatOf(view), err)
}

func (l local) WorkspaceList(ctx context.Context) (Workspaces, error) {
	views, err := l.svc.List(ctx)
	if err != nil {
		return Workspaces{}, refusal(err)
	}
	out := Workspaces{Workspaces: make([]Workspace, 0, len(views)), Presets: []Preset{}}
	for _, w := range views {
		ids := make([]string, 0, len(w.Schedules))
		for _, s := range w.Schedules {
			ids = append(ids, s.ID)
		}
		out.Workspaces = append(out.Workspaces, Workspace{
			Dir: w.Dir, Name: w.Name, Command: w.Command, Danger: w.Danger, Problem: w.Problem, Schedules: ids,
		})
	}
	for _, p := range l.svc.Presets(ctx) {
		out.Presets = append(out.Presets, Preset{ID: p.ID, Agent: p.Agent, Label: p.Label, Command: p.Command, Danger: p.Danger})
	}
	return out, nil
}

func (l local) WorkspaceCreate(ctx context.Context, in workspaces.WorkspaceCreateIn) (Workspace, error) {
	var command string
	for _, p := range l.svc.Presets(ctx) {
		if p.ID == in.Preset {
			command = p.Command
			break
		}
	}
	if command == "" {
		return Workspace{}, ops.Errorf(ops.KindNotFound, "no preset %q; workspace_list lists them in presets", in.Preset)
	}
	w, err := l.svc.CreateWorkspace(ctx, chatsvc.WorkspaceEdit{Dir: in.Dir, Name: in.Name, Command: command})
	if err != nil {
		return Workspace{}, refusal(err)
	}
	return Workspace{Dir: w.Dir, Name: w.Name, Command: w.Command, Danger: w.Danger, Problem: w.Problem, Schedules: []string{}}, nil
}

func (l local) ScheduleList(ctx context.Context, in workspaces.WorkspaceIn) (Schedules, error) {
	workspace := l.workspaceDir(in.Workspace)
	rows, err := l.schedules.List(ctx, workspace)
	if err != nil {
		return Schedules{}, refusal(err)
	}
	out := Schedules{Workspace: workspace, Schedules: make([]Schedule, 0, len(rows))}
	for _, row := range rows {
		out.Schedules = append(out.Schedules, scheduleOf(row))
	}
	return out, nil
}

func (l local) SchedulePut(ctx context.Context, in workspaces.SchedulePutIn) (Schedule, error) {
	row, err := l.svc.PutSchedule(ctx, l.workspaceDir(in.Workspace), chatsvc.SchedulePatch{
		ID: in.ID, Name: in.Name, Cron: in.Cron, Prompt: in.Prompt, Disabled: in.Disabled, OnMissed: in.OnMissed,
	})
	return answer(scheduleOf(row), err)
}

func (l local) ScheduleDelete(ctx context.Context, in workspaces.ScheduleIn) (ScheduleDeleted, error) {
	workspace := l.workspaceDir(in.Workspace)
	err := l.svc.RemoveSchedule(ctx, workspace, in.ID)
	return answer(ScheduleDeleted{Workspace: workspace, ID: in.ID, Deleted: true, At: time.Now()}, err)
}

func (l local) SchedulePreview(ctx context.Context, in workspaces.SchedulePreviewIn) (SchedulePreview, error) {
	preview, err := l.schedules.Preview(ctx, chatsvc.PreviewRequest{Workspace: l.workspaceDir(in.Workspace), Cron: in.Cron, Prompt: in.Prompt})
	if err != nil {
		return SchedulePreview{}, refusal(err)
	}
	out := SchedulePreview{
		Next: make([]string, 0, len(preview.Next)), Prompt: preview.Prompt, FirstRunPrompt: preview.FirstRunPrompt,
		CronError: preview.CronError, PromptError: preview.PromptError,
	}
	for _, at := range preview.Next {
		out.Next = append(out.Next, localTime(at))
	}
	return out, nil
}

func (l local) ScheduleRunList(ctx context.Context, in workspaces.ScheduleRunListIn) (ScheduleRuns, error) {
	runs, err := l.schedules.Runs(ctx, l.workspaceDir(in.Workspace), in.ID, in.Limit)
	if err != nil {
		return ScheduleRuns{}, refusal(err)
	}
	out := ScheduleRuns{Runs: make([]ScheduleRun, 0, len(runs))}
	for _, run := range runs {
		out.Runs = append(out.Runs, scheduleRunOf(run))
	}
	return out, nil
}

// workspaceDir accepts an absolute path where a directory name is expected,
// because HIVE_AGENT_WORKSPACE, which the argument descriptions send an agent
// to, holds the path. Anything but a direct child of the root passes through
// to the service's own validation.
func (l local) workspaceDir(arg string) string {
	if !filepath.IsAbs(arg) {
		return arg
	}
	root := l.svc.Store().Root()
	if root == "" || filepath.Dir(filepath.Clean(arg)) != filepath.Clean(root) {
		return arg
	}
	return filepath.Base(arg)
}

func scheduleOf(row chatsvc.ScheduleView) Schedule {
	view := Schedule{
		ID: row.ID, Name: row.Name, Cron: row.Cron, Prompt: row.Prompt,
		Disabled: row.Disabled, OnMissed: row.OnMissed,
	}
	if row.NextRunAt != nil {
		view.NextRunAt = localTime(*row.NextRunAt)
	}
	if row.LastRun != nil {
		last := scheduleRunOf(*row.LastRun)
		view.LastRun = &last
	}
	return view
}

func scheduleRunOf(run chatsvc.RunView) ScheduleRun {
	return ScheduleRun{
		ID: run.ID, ScheduleID: run.ScheduleID,
		ScheduledFor: localTime(run.ScheduledFor), StartedAt: localTime(run.StartedAt),
		Reason: run.Reason, Status: run.Status, Missed: run.Missed,
		Session: run.SessionID, Error: run.Error,
	}
}

func localTime(unixMilli int64) string {
	return time.UnixMilli(unixMilli).Local().Format(time.RFC3339)
}
