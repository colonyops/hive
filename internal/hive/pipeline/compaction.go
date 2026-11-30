package pipeline

import (
	"context"
	"os"
	"time"

	"github.com/rs/zerolog"

	"github.com/colonyops/hive/internal/hive/pipeline/store/queries"
)

type pipelineCompactor interface {
	Compact(context.Context, queries.CompactionPolicy) (queries.CompactionResult, error)
}

func compactAtStartup(ctx context.Context, db pipelineCompactor, path string, logger zerolog.Logger) {
	before, beforeErr := os.Stat(path)
	started := time.Now()
	result, compactErr := db.Compact(ctx, queries.DefaultCompactionPolicy())
	duration := time.Since(started)
	after, afterErr := os.Stat(path)

	if beforeErr != nil {
		logger.Warn().Err(beforeErr).Str("path", path).Msg("pipeline compaction: measure size before maintenance")
	}
	if afterErr != nil {
		logger.Warn().Err(afterErr).Str("path", path).Msg("pipeline compaction: measure size after maintenance")
	}

	if compactErr != nil {
		event := logger.Warn().Err(compactErr).Dur("duration", duration)
		if beforeErr == nil {
			event = event.Int64("before_bytes", before.Size())
		}
		if afterErr == nil {
			event = event.Int64("after_bytes", after.Size())
		}
		event.Msg("pipeline compaction failed; startup continuing")
		return
	}

	ratio := float64(0)
	if result.PageCount > 0 {
		ratio = float64(result.FreelistCount) / float64(result.PageCount)
	}
	if !result.Compacted {
		logger.Debug().
			Int64("page_count", result.PageCount).
			Int64("freelist_count", result.FreelistCount).
			Float64("reclaimable_ratio", ratio).
			Int64("reclaimable_bytes", result.ReclaimableBytes).
			Dur("duration", duration).
			Msg("pipeline compaction skipped")
		return
	}

	event := logger.Info().
		Int64("page_count", result.PageCount).
		Int64("freelist_count", result.FreelistCount).
		Float64("reclaimable_ratio", ratio).
		Int64("reclaimable_bytes", result.ReclaimableBytes).
		Dur("duration", duration)
	if beforeErr == nil {
		event = event.Int64("before_bytes", before.Size())
	}
	if afterErr == nil {
		event = event.Int64("after_bytes", after.Size())
	}
	event.Msg("pipeline database compacted")
}
