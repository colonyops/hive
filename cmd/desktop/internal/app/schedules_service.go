package app

import (
	"context"

	"github.com/colonyops/hive/internal/hive/chats"
)

// SchedulesService reads the schedules of a workspace on its host, with the
// app's error type. A workspace is "<server>:<dir>" on a server.
type SchedulesService struct {
	hosts *chatHosts
}

func (s *SchedulesService) List(ctx context.Context, workspace string) ([]chats.ScheduleView, error) {
	r, err := s.hosts.route(workspace)
	if err != nil {
		return nil, err
	}
	views, err := r.backend.ScheduleList(ctx, r.id)
	return qualifySchedules(r.server, views), r.fail(err)
}

func (s *SchedulesService) RunNow(ctx context.Context, workspace, id string) (chats.RunView, error) {
	r, err := s.hosts.route(workspace)
	if err != nil {
		return chats.RunView{}, err
	}
	run, err := r.backend.ScheduleRunNow(ctx, r.id, id)
	return qualifyRun(r.server, run), r.fail(err)
}

func (s *SchedulesService) Runs(ctx context.Context, workspace, id string, limit int) ([]chats.RunView, error) {
	r, err := s.hosts.route(workspace)
	if err != nil {
		return nil, err
	}
	runs, err := r.backend.ScheduleRuns(ctx, r.id, id, limit)
	return qualifyRuns(r.server, runs), r.fail(err)
}

func (s *SchedulesService) Preview(ctx context.Context, req chats.PreviewRequest) (chats.PreviewView, error) {
	r, err := s.hosts.route(req.Workspace)
	if err != nil {
		return chats.PreviewView{}, err
	}
	req.Workspace = r.id
	v, err := r.backend.SchedulePreview(ctx, req)
	return v, hostError(r.server, err)
}
