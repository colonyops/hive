package events

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
)

// The events a pipeline host relays to its clients over the daemon's Watch
// stream. A client publishes each one on its own bus, so its subscribers do
// not know whether the pipeline runs in-process.
var relayed = map[string]relayCodec{}

var _ = registerRelayed(
	relayOf[LogAppended](Coalesce()),
	relayOf[InboxUpdated](Coalesce()),
	relayOf[ActivityAppended](Coalesce()),
	relayOf[JobsUpdated](Coalesce()),
	relayOf[FlowsUpdated](Coalesce()),
	relayOf[ActionsUpdated](Coalesce()),
	relayOf[AgentWorkspacesUpdated](Coalesce()),
	relayOf[AgentChatsUpdated](Coalesce()),
	relayOf[SchedulesUpdated](Coalesce()),
	relayOf[ConnectionUpdated](Coalesce()),
	// A notification is the message, not state to re-read, so none may be
	// coalesced away.
	relayOf[NotificationRaised](Buffer(32)),
	relayOf[NotificationRequested](Buffer(32)),
)

type relayCodec struct {
	decode    func([]byte) (Event, error)
	subscribe func(ctx context.Context, b *Bus, name string, fn func(context.Context, Event)) (cancel func())
}

type namedCodec struct {
	name  string
	codec relayCodec
}

func relayOf[E Event](p Policy) namedCodec {
	var zero E
	return namedCodec{name: zero.eventName(), codec: relayCodec{
		decode: func(payload []byte) (Event, error) {
			var e E
			if err := json.Unmarshal(payload, &e); err != nil {
				return nil, err
			}
			return e, nil
		},
		subscribe: func(ctx context.Context, b *Bus, name string, fn func(context.Context, Event)) func() {
			return Subscribe(ctx, b, name, p, func(ctx context.Context, e E) { fn(ctx, e) })
		},
	}}
}

func registerRelayed(codecs ...namedCodec) struct{} {
	for _, c := range codecs {
		relayed[c.name] = c.codec
	}
	return struct{}{}
}

// Name is e's wire name, such as "inbox.updated".
func Name(e Event) string { return e.eventName() }

// RelayedNames lists the events SubscribeRelayed delivers, sorted.
func RelayedNames() []string {
	names := make([]string, 0, len(relayed))
	for name := range relayed {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// Decode turns a relayed event's name and JSON back into its typed payload.
func Decode(name string, payload []byte) (Event, error) {
	codec, ok := relayed[name]
	if !ok {
		return nil, fmt.Errorf("events: %q is not a relayed event", name)
	}
	e, err := codec.decode(payload)
	if err != nil {
		return nil, fmt.Errorf("events: decode %q: %w", name, err)
	}
	return e, nil
}

// SubscribeRelayed subscribes fn to every relayed event whose name is in
// topics, or to all of them when topics is empty. State signals coalesce per
// event type; notifications queue.
func SubscribeRelayed(ctx context.Context, b *Bus, name string, topics []string, fn func(context.Context, Event)) (cancel func()) {
	var cancels []func()
	for _, topic := range RelayedNames() {
		if len(topics) > 0 && !slices.Contains(topics, topic) {
			continue
		}
		cancels = append(cancels, relayed[topic].subscribe(ctx, b, name+"."+topic, fn))
	}
	return func() {
		for _, c := range cancels {
			c()
		}
	}
}
