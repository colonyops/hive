package app

import (
	"context"

	"github.com/colonyops/hive/internal/hive/chats"
)

// SchedulesService gives the schedule reads the app's error type.
type SchedulesService struct {
	schedules *chats.Schedules
}

func (s *SchedulesService) List(ctx context.Context, workspace string) ([]chats.ScheduleView, error) {
	return fromRefusal1(s.schedules.List(ctx, workspace))
}

func (s *SchedulesService) RunNow(ctx context.Context, workspace, id string) (chats.RunView, error) {
	return fromRefusal1(s.schedules.RunNow(ctx, workspace, id))
}

func (s *SchedulesService) Runs(ctx context.Context, workspace, id string, limit int) ([]chats.RunView, error) {
	return fromRefusal1(s.schedules.Runs(ctx, workspace, id, limit))
}

func (s *SchedulesService) Preview(ctx context.Context, req chats.PreviewRequest) (chats.PreviewView, error) {
	return fromRefusal1(s.schedules.Preview(ctx, req))
}
