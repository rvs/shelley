package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"shelley.exe.dev/server/notifications"
	"shelley.exe.dev/sharing"
)

// What the UI shows of shared pages beyond publishing them: the pages of a
// conversation, what is new on them, and research they ask for.

func (s *Server) registerSharedPagesRoutes(api *http.ServeMux) {
	api.HandleFunc("POST /api/share/handed", s.handleShareHanded)
	api.HandleFunc("GET /api/conversation/{id}/pages", s.handleConversationPages)
}

// shareNoticeRoutine passes what is new for this user on the share service
// (comments, replies, pages shared with them, answers to their forms) on to
// their notification channels and open browser tabs.
func (s *Server) shareNoticeRoutine(ctx context.Context) {
	retry := time.NewTicker(30 * time.Second)
	defer retry.Stop()
	c := sharing.Local()
	for {
		if shareAvailable() {
			err := s.pushShareNotices(ctx, c)
			if err == nil {
				continue // the request waited for news itself
			}
			s.logger.Warn("share notices", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-retry.C:
		}
	}
}

func (s *Server) pushShareNotices(ctx context.Context, c sharing.Host) error {
	notices, err := c.Notices(ctx)
	if err != nil {
		return err
	}
	for _, n := range notices {
		payload := notifications.NoticePayload{Title: n.Text(), URL: n.URL}
		if n.Kind == "comment" || n.Kind == "reply" || n.Kind == "mention" || n.Kind == "failed" {
			payload.Body = n.Body
		}
		event := notifications.Event{Type: notifications.EventNotice, Timestamp: n.CreatedAt, Payload: payload}
		s.notifDispatcher.Dispatch(ctx, event)
		s.broadcast(StreamResponse{NotificationEvent: &event})
		if err := c.Pushed(ctx, n); err != nil {
			return err
		}
	}
	return nil
}

// handleShareHanded records that a research need filed on a page was sent to
// the conversation behind it.
func (s *Server) handleShareHanded(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Owner string `json:"owner"`
		Slug  string `json:"slug"`
		ID    int64  `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	if err := sharing.Local().Handed(r.Context(), req.Owner, req.Slug, req.ID); err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
