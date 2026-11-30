package app

import (
	"fmt"
	"strings"

	"github.com/colonyops/hive/internal/hive/chats/schedule"
)

func scheduleRunDetail(run schedule.Run) string {
	parts := []string{string(run.Reason)}
	if run.Missed > 0 {
		parts = append(parts, fmt.Sprintf("%d missed", run.Missed))
	}
	if run.SessionID != "" {
		parts = append(parts, fmt.Sprintf("chat %s", run.SessionID))
	}
	if run.Error != "" {
		parts = append(parts, run.Error)
	}
	return strings.Join(parts, " · ")
}
