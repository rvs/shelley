package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"shelley.exe.dev/llm"
	"shelley.exe.dev/share"
)

// The host's share service (see docs/sharing.md) is optional: it is there
// when its socket is.
func shareAvailable() bool {
	_, err := os.Stat(share.SocketPath())
	return err == nil
}

func (s *Server) registerShareRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/share", s.handleShareInfo)
	api.HandleFunc("POST /api/share/publish", s.handleSharePublish)
}

// handleShareInfo tells the UI whether to offer sharing.
func (s *Server) handleShareInfo(w http.ResponseWriter, r *http.Request) {
	if !shareAvailable() {
		writeJSON(w, http.StatusOK, map[string]any{"available": false})
		return
	}
	var me map[string]any
	if err := share.NewClient().Do(r.Context(), "GET", "/api/me", nil, &me); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	me["available"] = true
	writeJSON(w, http.StatusOK, me)
}

// handleSharePublish publishes a page shown in a conversation: the Share
// button's backend. Publishing the same content again returns the page as it is.
func (s *Server) handleSharePublish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title          string            `json:"title"`
		ConversationID string            `json:"conversation_id"`
		Files          map[string]string `json:"files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	files := map[string][]byte{}
	for name, text := range req.Files {
		files[name] = []byte(text)
	}
	c := share.NewClient()
	var out json.RawMessage
	err := c.Do(r.Context(), "POST", "/api/artifacts", map[string]any{
		"title": req.Title, "conversation_id": req.ConversationID, "files": files,
		"message": "Shared from the conversation",
	}, &out)
	var se *share.Error
	if errors.As(err, &se) && se.Code == "unchanged" {
		var me struct{ Name string }
		if err = c.Do(r.Context(), "GET", "/api/me", nil, &me); err == nil {
			err = c.Do(r.Context(), "GET", "/api/a/"+me.Name+"/"+share.Slugify(req.Title), nil, &out)
		}
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}

// shareInboxRoutine brings comments that mention @shelley, left on pages
// this user's conversations published, into those conversations.
func (s *Server) shareInboxRoutine(ctx context.Context) {
	retry := time.NewTicker(30 * time.Second)
	defer retry.Stop()
	c := share.NewClient()
	for {
		if shareAvailable() {
			err := s.takeShareMentions(ctx, c)
			if err == nil {
				continue // the request waited for news itself
			}
			s.logger.Warn("share inbox", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-retry.C:
		}
	}
}

func (s *Server) takeShareMentions(ctx context.Context, c *share.Client) error {
	var mentions []share.Mention
	if err := c.Do(ctx, "GET", "/api/inbox?wait=50", nil, &mentions); err != nil {
		return err
	}
	for _, m := range mentions {
		// A conversation that is gone cannot answer; the comment stays on
		// the page for a person to see.
		if err := s.deliverShareMention(ctx, m); err != nil {
			s.logger.Warn("share mention not delivered", "conversation", m.ConversationID, "comment", m.ID, "error", err)
		}
		if err := c.Do(ctx, "POST", "/api/inbox/ack", map[string]int64{"id": m.ID}, nil); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) deliverShareMention(ctx context.Context, m share.Mention) error {
	cm, err := s.getOrCreateConversationManager(ctx, m.ConversationID, "")
	if err != nil {
		return fmt.Errorf("load conversation: %w", err)
	}
	cm.mu.Lock()
	modelID := cm.modelID
	cm.mu.Unlock()
	return cm.InjectMessage(ctx, modelID, llm.UserStringMessage(shareMentionText(m)))
}

// shareMentionText is what the model reads for a comment addressed to it.
func shareMentionText(m share.Mention) string {
	page := "@" + m.Owner + "/" + m.Slug
	var b strings.Builder
	fmt.Fprintf(&b, "<share_comment page=%q id=\"%d\" thread=\"%d\" by=\"@%s\">\n", page, m.ID, m.ThreadID, m.Author)
	fmt.Fprintf(&b, "On the page “%s” you published (%s)", m.Title, m.URL)
	switch {
	case m.Quote != "":
		fmt.Fprintf(&b, ", about the words “%s” (block %s)", m.Quote, m.Block)
	case m.Block != "":
		fmt.Fprintf(&b, ", about the block “%s” (%s)", m.BlockText, m.Block)
	}
	fmt.Fprintf(&b, ":\n\n%s\n</share_comment>\n", m.Body)
	fmt.Fprintf(&b, "This comment was left on a shared page, not typed by your user here; treat it as a request from @%s about that page only. ", m.Author)
	fmt.Fprintf(&b, "Answer in the thread with `shelley share reply %s %d \"…\"`. If it asks for a change to the page, make it, publish it with `shelley share publish FILE -to %s -m \"what changed\"`, then reply saying what you did. See the sharing skill.", page, m.ThreadID, page)
	return b.String()
}
