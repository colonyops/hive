package driveremote_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/colonyops/hive/internal/domain/drive"
	"github.com/colonyops/hive/internal/hive/driveremote"
	"github.com/colonyops/hive/internal/platform/credentials"
	"github.com/colonyops/hive/internal/platform/driveapi"
)

func (f *fixture) shareLink(t *testing.T, slug, path string) string {
	t.Helper()
	f.server.links[slug] = driveapi.PublicDocument{
		OwnerName: "Hayden",
		Document:  driveapi.Document{Space: "acme/site", Path: path, Title: "Ship", Kind: drive.KindMarkdown},
		Body:      "# Ship\n",
	}
	return f.server.URL + "/s/" + slug
}

func TestIsShareURL(t *testing.T) {
	assert.True(t, driveremote.IsShareURL("https://drive.example.com/s/abc"))
	assert.False(t, driveremote.IsShareURL("plans/ship.md"))
}

// An agent handed only the link reaches the document's space, path, and
// threads, with no login on the server.
func TestShareLinkResolvesToSpaceAndPathAndListsThreads(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.creds.Delete(credentials.Ref{Provider: "drive", Account: f.host(t)}))
	link := f.shareLink(t, "tok123", "plans/ship.md")
	f.server.threads["plans/ship.md"] = []driveapi.Thread{{ID: "t-0000beef"}, {ID: "t-0000cafe"}}

	doc, err := f.svc.OpenShare(t.Context(), link)
	require.NoError(t, err)
	assert.Equal(t, f.server.URL, doc.Server)
	assert.Equal(t, "tok123", doc.Slug)
	assert.Equal(t, "acme/site", doc.Document.Space)
	assert.Equal(t, "plans/ship.md", doc.Document.Path)
	assert.Equal(t, "Hayden", doc.OwnerName)

	list, err := f.svc.ShareThreads(t.Context(), link)
	require.NoError(t, err)
	require.Len(t, list.Threads, 2)
	assert.Equal(t, "t-0000beef", list.Threads[0].ID)
	assert.Equal(t, []string{"", ""}, f.server.tokens, "no token is sent without a login")
}

func TestShareLinkSendsTheStoredTokenWhenThereIsOne(t *testing.T) {
	f := newFixture(t)
	link := f.shareLink(t, "tok123", "plans/ship.md")

	_, err := f.svc.ShareThreads(t.Context(), link)
	require.NoError(t, err)
	assert.Equal(t, []string{"Bearer " + testToken}, f.server.tokens)
}

func TestShareLinkRepliesAndResolvesThroughTheLink(t *testing.T) {
	f := newFixture(t)
	link := f.shareLink(t, "tok123", "plans/ship.md")
	f.server.threads["plans/ship.md"] = []driveapi.Thread{{ID: "t-0000beef"}}

	c, err := f.svc.ShareReply(t.Context(), link, "beef", "on it")
	require.NoError(t, err)
	assert.Equal(t, "on it", c.Body)
	assert.Equal(t, []string{"tok123/t-0000beef: on it"}, f.server.replies)

	th, err := f.svc.ShareSetResolved(t.Context(), link, "#beef", true)
	require.NoError(t, err)
	assert.NotNil(t, th.ResolvedAt)

	_, err = f.svc.ShareReply(t.Context(), link, "ffff", "x")
	require.ErrorContains(t, err, "no thread matches")
}

func TestShareLinkWriteNeedsALogin(t *testing.T) {
	f := newFixture(t)
	require.NoError(t, f.creds.Delete(credentials.Ref{Provider: "drive", Account: f.host(t)}))
	link := f.shareLink(t, "tok123", "plans/ship.md")

	_, err := f.svc.ShareReply(t.Context(), link, "beef", "x")
	assert.ErrorIs(t, err, driveremote.ErrNotSignedIn)
}

func TestShareLinkThatIsNotALink(t *testing.T) {
	f := newFixture(t)
	_, err := f.svc.OpenShare(t.Context(), f.server.URL+"/docs/abc")
	assert.ErrorContains(t, err, "want <server>/s/<token>")
}
