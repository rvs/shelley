package share

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
)

// DefaultSocket is where the service listens for the Shelleys of the host.
const DefaultSocket = "/run/shelley-share/share.sock"

// SocketPath is the service's socket: $SHELLEY_SHARE_SOCKET or DefaultSocket.
func SocketPath() string {
	if p := os.Getenv("SHELLEY_SHARE_SOCKET"); p != "" {
		return p
	}
	return DefaultSocket
}

// Client calls the service over its Unix socket, as the user running the process.
type Client struct{ http *http.Client }

func NewClient() *Client {
	path := SocketPath()
	return &Client{http: &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", path)
		},
	}}}
}

// Error is a refusal from the service. Its text says what to do next.
type Error struct {
	Code string `json:"code"`
	Msg  string `json:"error"`
}

func (e *Error) Error() string { return e.Msg }

// Do sends in (as JSON, when not nil) and decodes the answer into out (when not nil).
func (c *Client) Do(ctx context.Context, method, path string, in, out any) error {
	data, err := c.Raw(ctx, method, path, in)
	if err != nil || out == nil || len(data) == 0 {
		return err
	}
	return json.Unmarshal(data, out)
}

// Raw is Do returning the response body as is.
func (c *Client) Raw(ctx context.Context, method, path string, in any) ([]byte, error) {
	var body io.Reader
	if in != nil {
		b, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://share"+path, body)
	if err != nil {
		return nil, err
	}
	res, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("the share service is not reachable at %s: %w", SocketPath(), err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(res.Body)
	if err != nil {
		return nil, err
	}
	if res.StatusCode >= 400 {
		e := &Error{}
		if err := json.Unmarshal(data, e); err != nil {
			return nil, fmt.Errorf("share service: %s: %s", res.Status, data)
		}
		return nil, e
	}
	return data, nil
}
