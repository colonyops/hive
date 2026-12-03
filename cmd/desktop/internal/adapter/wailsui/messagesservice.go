package wailsui

import (
	"context"

	"github.com/colonyops/hive/cmd/desktop/internal/app"
	"github.com/colonyops/hive/internal/domain/messaging"
)

type MessagesService struct {
	messages *app.MessagesService
}

func NewMessagesService(messages *app.MessagesService) *MessagesService {
	return &MessagesService{messages: messages}
}

func (s *MessagesService) Browse(ctx context.Context, filter messaging.BrowseFilter) (app.MessagePage, error) {
	return s.messages.Browse(ctx, filter)
}
