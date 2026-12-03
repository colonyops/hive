package driveremote

import (
	"context"
	"fmt"
	"strings"

	"github.com/colonyops/hive/internal/platform/credentials"
	"github.com/colonyops/hive/internal/platform/driveapi"
)

// IsShareURL reports whether ref is a link rather than a document path: a
// drive path never holds "://".
func IsShareURL(ref string) bool {
	return strings.Contains(ref, "://")
}

// SharedDocument is the document a share link names, on the server the link
// points at.
type SharedDocument struct {
	Server string
	Slug   string
	driveapi.PublicDocument
}

// OpenShare reads the document a share link names: its space, path, owner,
// and a markdown body. A share link needs no login.
func (s *Service) OpenShare(ctx context.Context, shareURL string) (SharedDocument, error) {
	client, server, slug, err := s.linkClient(shareURL)
	if err != nil {
		return SharedDocument{}, err
	}
	doc, err := client.Shared(ctx, slug)
	if err != nil {
		return SharedDocument{}, err
	}
	return SharedDocument{Server: server, Slug: slug, PublicDocument: doc}, nil
}

// ShareThreads lists the threads on the document a share link names.
func (s *Service) ShareThreads(ctx context.Context, shareURL string) (driveapi.ThreadList, error) {
	client, _, slug, err := s.linkClient(shareURL)
	if err != nil {
		return driveapi.ThreadList{}, err
	}
	return client.LinkThreads(ctx, slug)
}

// ShareReply answers a thread on the document a share link names. It needs a
// login on the link's server.
func (s *Service) ShareReply(ctx context.Context, shareURL, thread, body string) (driveapi.Comment, error) {
	client, slug, t, err := s.findLinkThread(ctx, shareURL, thread)
	if err != nil {
		return driveapi.Comment{}, err
	}
	return client.LinkReply(ctx, slug, t.ID, body)
}

// ShareSetResolved resolves or reopens a thread on the document a share link
// names. It needs a login on the link's server.
func (s *Service) ShareSetResolved(ctx context.Context, shareURL, thread string, resolved bool) (driveapi.Thread, error) {
	client, slug, t, err := s.findLinkThread(ctx, shareURL, thread)
	if err != nil {
		return driveapi.Thread{}, err
	}
	return client.LinkSetResolved(ctx, slug, t.ID, resolved)
}

func (s *Service) findLinkThread(ctx context.Context, shareURL, thread string) (*driveapi.Client, string, driveapi.Thread, error) {
	server, slug, err := driveapi.ParseShareURL(shareURL)
	if err != nil {
		return nil, "", driveapi.Thread{}, err
	}
	client, _, err := s.client(server)
	if err != nil {
		return nil, "", driveapi.Thread{}, err
	}
	list, err := client.LinkThreads(ctx, slug)
	if err != nil {
		return nil, "", driveapi.Thread{}, err
	}
	t, err := ResolveThread(list.Threads, thread)
	if err != nil {
		return nil, "", driveapi.Thread{}, err
	}
	return client, slug, t, nil
}

// linkClient sends the stored token for the link's server when there is one,
// and no token otherwise: the read routes of a link are public.
func (s *Service) linkClient(shareURL string) (*driveapi.Client, string, string, error) {
	server, slug, err := driveapi.ParseShareURL(shareURL)
	if err != nil {
		return nil, "", "", err
	}
	host, err := driveapi.Host(server)
	if err != nil {
		return nil, "", "", err
	}
	token, err := credentials.Resolve(s.creds, credentials.Ref{Provider: provider, Account: host})
	if err != nil {
		s.log.Debug().Err(err).Str("host", host).Msg("read the drive token; reading the share link without it")
		token = ""
	}
	client, err := driveapi.NewClient(server, func() string { return token })
	if err != nil {
		return nil, "", "", fmt.Errorf("share link: %w", err)
	}
	return client, server, slug, nil
}
