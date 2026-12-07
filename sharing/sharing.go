// Package sharing is Shelley's whole knowledge of spacecat, the host's
// service for publishing pages (github.com/aifoundry-org/spacecat). Nothing
// else in Shelley imports spacecat, and this package builds in only its
// client, which depends on the standard library. A test holds both.
//
// The service is optional: it is there when its socket is. Agents use it
// through the `spacecat` command; this package is what Shelley itself does.
package sharing

import (
	"context"
	"encoding/json"
	"errors"
	"os"

	"github.com/aifoundry-org/spacecat/client"
)

// Host is the share service of this host, as the user running Shelley.
type Host struct{ c *client.Client }

func Local() Host { return Host{client.New()} }

func (h Host) Available() bool {
	_, err := os.Stat(client.SocketPath())
	return err == nil
}

// Me is who the service takes us for and where browsers reach it.
func (h Host) Me(ctx context.Context) (map[string]any, error) {
	var me map[string]any
	return me, h.c.Do(ctx, "GET", "/api/me", nil, &me)
}

// Publish publishes files as the page named by title, on behalf of a
// conversation, and returns the page. Publishing what is already there
// returns the page as it is.
func (h Host) Publish(ctx context.Context, title, conversationID string, files map[string]string) (json.RawMessage, error) {
	data := map[string][]byte{}
	for name, text := range files {
		data[name] = []byte(text)
	}
	var page json.RawMessage
	err := h.c.Do(ctx, "POST", "/api/artifacts", map[string]any{
		"title": title, "conversation_id": conversationID, "files": data,
		"message": "Shared from the conversation",
	}, &page)
	var refused *client.Error
	if errors.As(err, &refused) && refused.Code == "unchanged" {
		var me struct{ Name string }
		if err = h.c.Do(ctx, "GET", "/api/me", nil, &me); err == nil {
			err = h.c.Do(ctx, "GET", "/api/a/"+me.Name+"/"+client.SlugFor(title), nil, &page)
		}
	}
	return page, err
}
