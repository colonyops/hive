package pipeline

import (
	"context"

	"github.com/colonyops/hive/internal/hive/pipeline/dispatch"
	"github.com/colonyops/hive/internal/hive/pipeline/events"
)

// observedNotifier decorates the host's delivery port so the bus learns when a
// notify terminal's notification reaches the user. dispatch's NotifyExecutor
// never touches the bus, so the wrap happens where the port enters the
// pipeline. Only a successful delivery publishes: dispatch retries a failed
// one, so announcing on error would report a notification the user never saw.
// A nil port stays nil, because NotifyExecutor turns a nil notifier into a
// typed failure.
func (r *Runner) observedNotifier(next dispatch.SystemNotifier) dispatch.SystemNotifier {
	if next == nil {
		return nil
	}
	return systemNotifierFunc(func(ctx context.Context, in dispatch.SystemNotification) error {
		if err := next.Notify(ctx, in); err != nil {
			return err
		}
		profileID, _ := in.Data["profileId"].(string)
		itemID, _ := in.Data["itemId"].(int64)
		// The Runner's lifetime, not the command's: a Buffer subscriber's
		// blocking wait is bounded by whether the pipeline still runs, not by
		// a dispatch command's deadline.
		//nolint:contextcheck // deliberate -- see comment above
		r.bus.Publish(r.ctx, events.NotificationRaised{
			ProfileID: profileID,
			ItemID:    itemID,
			Title:     in.Title,
			Body:      in.Body,
			Severity:  in.Severity,
			InApp:     in.InApp,
		})
		return nil
	})
}

type systemNotifierFunc func(ctx context.Context, n dispatch.SystemNotification) error

func (f systemNotifierFunc) Notify(ctx context.Context, n dispatch.SystemNotification) error {
	return f(ctx, n)
}
