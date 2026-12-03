package app

import (
	"context"

	"github.com/colonyops/hive/internal/domain/messaging"
	"github.com/colonyops/hive/internal/hive"
)

type MessagePage struct {
	Messages []messaging.Message `json:"messages"`
	Topics   []string            `json:"topics"`
	More     bool                `json:"more"`
}

type MessagesService struct {
	hive *hive.Engine
}

func newMessagesService(engine *hive.Engine) *MessagesService {
	return &MessagesService{hive: engine}
}

func (s *MessagesService) Browse(ctx context.Context, filter messaging.BrowseFilter) (MessagePage, error) {
	if s.hive == nil {
		return MessagePage{}, Errorf(KindUnavailable, "messages are unavailable")
	}
	if filter.Kind != "" && filter.Kind != "all" && filter.Kind != "direct" && filter.Kind != "topic" {
		return MessagePage{}, Errorf(KindInvalid, "message kind must be all, direct, or topic")
	}
	if filter.BeforeID != "" && filter.BeforeCreatedAt.IsZero() {
		return MessagePage{}, Errorf(KindInvalid, "a message cursor needs its publication time")
	}
	if filter.Limit <= 0 || filter.Limit > 500 {
		filter.Limit = 200
	}
	limit := filter.Limit
	filter.Limit++
	messages := s.hive.Messages()
	rows, err := messages.Browse(ctx, filter)
	if err != nil {
		return MessagePage{}, Wrap(err, KindInternal, "browsing messages")
	}
	more := len(rows) > limit
	if more {
		rows = rows[:limit]
	}
	topics, err := messages.ListTopics(ctx)
	if err != nil {
		return MessagePage{}, Wrap(err, KindInternal, "listing message topics")
	}
	return MessagePage{Messages: rows, Topics: topics, More: more}, nil
}
