// Package chatapi is the seam the engine's chat, agent workspace and schedule
// operations call: the process that runs the chats serves it, and every other
// process reaches that one through it.
package chatapi

import (
	"context"
	"time"

	"github.com/colonyops/hive/internal/ops/chats"
	"github.com/colonyops/hive/internal/ops/workspaces"
)

// API answers the chat operations. A refusal is an *ops.Error.
type API interface {
	ChatList(ctx context.Context, in chats.ChatListIn) (Chats, error)
	ChatCreate(ctx context.Context, in chats.ChatCreateIn) (Chat, error)
	ChatUpdate(ctx context.Context, in chats.ChatUpdateIn) (Chat, error)
	ChatStart(ctx context.Context, in chats.ChatIn) (Chat, error)
	ChatClose(ctx context.Context, in chats.ChatIn) (ChatClosed, error)
	ChatDelete(ctx context.Context, in chats.ChatIn) (ChatDeleted, error)
	ChatEnd(ctx context.Context, in chats.ChatEndIn) (ChatEnding, error)
	ChatPinPut(ctx context.Context, in chats.ChatIn) (Chat, error)
	ChatPinDelete(ctx context.Context, in chats.ChatIn) (Chat, error)

	WorkspaceList(ctx context.Context) (Workspaces, error)
	WorkspaceCreate(ctx context.Context, in workspaces.WorkspaceCreateIn) (Workspace, error)
	ScheduleList(ctx context.Context, in workspaces.WorkspaceIn) (Schedules, error)
	SchedulePut(ctx context.Context, in workspaces.SchedulePutIn) (Schedule, error)
	ScheduleDelete(ctx context.Context, in workspaces.ScheduleIn) (ScheduleDeleted, error)
	SchedulePreview(ctx context.Context, in workspaces.SchedulePreviewIn) (SchedulePreview, error)
	ScheduleRunList(ctx context.Context, in workspaces.ScheduleRunListIn) (ScheduleRuns, error)
}

type Chat struct {
	ID        string `json:"id"`
	Workspace string `json:"workspace"`
	Name      string `json:"name"`
	Agent     string `json:"agent"`
	Slug      string `json:"slug"             jsonschema:"The chat's tmux session name."`
	Running   bool   `json:"running"          jsonschema:"Whether a terminal runs the chat now."`
	PinnedAt  int64  `json:"pinnedAt"         jsonschema:"Unix milliseconds when the chat was pinned to the Code sidebar; 0 when it is not pinned."`
	Notice    string `json:"notice,omitempty"`
	Server    string `json:"server,omitempty" jsonschema:"The server under servers: in config.yaml that runs the chat. Absent for this machine."`
}

type Chats struct {
	Chats []Chat `json:"chats"`
}

type ChatClosed struct {
	ID     string `json:"id"`
	Closed bool   `json:"closed" jsonschema:"true when a terminal was running and is now stopped; false when none ran."`
}

type ChatDeleted struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted" jsonschema:"Always true: a delete that did not happen is an error."`
}

type ChatEnding struct {
	ID     string    `json:"id"`
	EndsAt time.Time `json:"endsAt" jsonschema:"When the chat stops and is deleted."`
}

type Workspace struct {
	Dir       string   `json:"dir"               jsonschema:"The directory name every schedule tool's workspace argument takes."`
	Name      string   `json:"name"`
	Command   string   `json:"command"`
	Danger    bool     `json:"danger"`
	Problem   string   `json:"problem,omitempty"`
	Schedules []string `json:"schedules"         jsonschema:"The ids of the workspace's schedules."`
}

type Preset struct {
	ID      string `json:"id"`
	Agent   string `json:"agent"`
	Label   string `json:"label"`
	Command string `json:"command"`
	Danger  bool   `json:"danger"`
}

type Workspaces struct {
	Workspaces []Workspace `json:"workspaces"`
	Presets    []Preset    `json:"presets"    jsonschema:"The command presets workspace_create takes."`
}

// The schedule answers carry times as RFC 3339 in local time: cron is local
// time, and "Friday at 09:00" is what a model reasons about.

type Schedule struct {
	ID        string       `json:"id"`
	Name      string       `json:"name,omitempty"      jsonschema:"As stored. Absent when the schedule has none; the UI and the launched chat then use the id."`
	Cron      string       `json:"cron"`
	Prompt    string       `json:"prompt"`
	Disabled  bool         `json:"disabled"`
	OnMissed  string       `json:"onMissed"`
	NextRunAt string       `json:"nextRunAt,omitempty" jsonschema:"RFC 3339, local time. Absent when the schedule is disabled or its cron does not parse."`
	LastRun   *ScheduleRun `json:"lastRun,omitempty"   jsonschema:"The newest run whatever its outcome. Absent when the schedule has never run."`
}

type ScheduleRun struct {
	ID           int64   `json:"id"`
	ScheduleID   string  `json:"scheduleId"`
	ScheduledFor string  `json:"scheduledFor"      jsonschema:"RFC 3339, local time: the occurrence this run honored."`
	StartedAt    string  `json:"startedAt"`
	Reason       string  `json:"reason"            jsonschema:"due, catch_up, or manual."`
	Status       string  `json:"status"            jsonschema:"launched, skipped, or failed."`
	Missed       int     `json:"missed"            jsonschema:"How many earlier occurrences were folded into this run."`
	Session      *string `json:"session,omitempty" jsonschema:"The chat the run launched. Absent when it launched none, and once that chat has ended: a scheduled chat deletes itself when its task is done."`
	Error        string  `json:"error,omitempty"`
}

type Schedules struct {
	Workspace string     `json:"workspace"`
	Schedules []Schedule `json:"schedules"`
}

type ScheduleDeleted struct {
	Workspace string    `json:"workspace"`
	ID        string    `json:"id"`
	Deleted   bool      `json:"deleted"   jsonschema:"Always true: a delete that did not happen is an error."`
	At        time.Time `json:"at"        jsonschema:"When it was deleted."`
}

type SchedulePreview struct {
	Next           []string `json:"next"                  jsonschema:"The next occurrences the cron produces, RFC 3339 local time. Empty when it does not parse."`
	Prompt         string   `json:"prompt"                jsonschema:"The template rendered against sample data with a previous run behind it. Empty when it does not render."`
	FirstRunPrompt string   `json:"firstRunPrompt"        jsonschema:"The same template as the first run sees it, with .LastRun unset. Empty when it does not render."`
	CronError      string   `json:"cronError,omitempty"`
	PromptError    string   `json:"promptError,omitempty" jsonschema:"Why the template does not render. One that only fails on the first run says so."`
}

type ScheduleRuns struct {
	Runs []ScheduleRun `json:"runs"`
}
