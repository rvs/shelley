package sharing

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"

	"github.com/aifoundry-org/spacecat/client"
)

// Notice is something new for the user on the pages they can open.
type Notice = client.Notice

// PagesOf lists the pages the conversations published, as the service
// describes them.
func (h Host) PagesOf(ctx context.Context, conversationIDs ...string) (json.RawMessage, error) {
	var pages json.RawMessage
	return pages, h.c.Do(ctx, "GET", "/api/artifacts?conversation="+url.QueryEscape(strings.Join(conversationIDs, ",")), nil, &pages)
}

// Notices waits for news for the user that was not yet passed on to them.
func (h Host) Notices(ctx context.Context) ([]Notice, error) {
	var notices []Notice
	return notices, h.c.Do(ctx, "GET", "/api/notices/push?wait=50", nil, &notices)
}

// Pushed says a notice was passed on.
func (h Host) Pushed(ctx context.Context, n Notice) error {
	return h.c.Do(ctx, "POST", "/api/notices/pushed", map[string]int64{"id": n.ID}, nil)
}

// Handed records that a research need filed on a page was sent to the
// conversation behind it.
func (h Host) Handed(ctx context.Context, owner, slug string, comment int64) error {
	return h.c.Do(ctx, "POST", fmt.Sprintf("/api/a/%s/%s/comments/%d/handed", url.PathEscape(owner), url.PathEscape(slug), comment), nil, nil)
}
