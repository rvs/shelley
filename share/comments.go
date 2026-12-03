package share

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"shelley.exe.dev/share/sharedb"
)

// Emoji is the fixed set a comment can be reacted to with.
var Emoji = []string{"👍", "👎", "❤️", "🎉", "😄", "🤔", "👀", "🙏", "✅", "❌", "🔥", "🚀"}

type reactionJSON struct {
	Emoji string   `json:"emoji"`
	By    []string `json:"by"`
}

type commentJSON struct {
	ID        int64          `json:"id"`
	ParentID  *int64         `json:"parent_id,omitempty"`
	Author    string         `json:"author"`
	Agent     bool           `json:"agent"`
	Version   int64          `json:"version"`
	Block     string         `json:"block,omitempty"`
	BlockText string         `json:"block_text,omitempty"`
	Quote     string         `json:"quote,omitempty"`
	Body      string         `json:"body"`
	Resolved  bool           `json:"resolved"`
	Asked     bool           `json:"asked"`     // meant for the page's Shelley
	Delivered bool           `json:"delivered"` // and that Shelley has it
	CreatedAt time.Time      `json:"created_at"`
	Reactions []reactionJSON `json:"reactions"`
	Replies   []commentJSON  `json:"replies"`
}

func commentOf(c sharedb.Comment) commentJSON {
	return commentJSON{
		ID: c.ID, ParentID: c.ParentID, Author: c.Author, Agent: c.Agent, Version: c.Version,
		Block: c.Block, BlockText: c.BlockText, Quote: c.Quote, Body: c.Body, Resolved: c.Resolved, Asked: c.Asked, Delivered: c.Delivered,
		CreatedAt: c.CreatedAt, Reactions: []reactionJSON{}, Replies: []commentJSON{},
	}
}

// handleComments returns the threads: top-level comments, each with its replies.
func (s *Server) handleComments(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleView)
	if err != nil {
		return err
	}
	rows, err := s.store.q.ListComments(r.Context(), a.ID)
	if err != nil {
		return err
	}
	reactions, err := s.store.q.ListReactions(r.Context(), a.ID)
	if err != nil {
		return err
	}
	byComment := map[int64][]reactionJSON{}
	for _, re := range reactions {
		list := byComment[re.CommentID]
		i := slices.IndexFunc(list, func(x reactionJSON) bool { return x.Emoji == re.Emoji })
		if i < 0 {
			list = append(list, reactionJSON{Emoji: re.Emoji})
			i = len(list) - 1
		}
		list[i].By = append(list[i].By, re.Author)
		byComment[re.CommentID] = list
	}
	threads := []commentJSON{}
	index := map[int64]int{}
	for _, c := range rows {
		cj := commentOf(c)
		if rs := byComment[c.ID]; rs != nil {
			cj.Reactions = rs
		}
		if c.ParentID == nil {
			index[c.ID] = len(threads)
			threads = append(threads, cj)
		} else if i, ok := index[*c.ParentID]; ok {
			threads[i].Replies = append(threads[i].Replies, cj)
		}
	}
	writeJSON(w, 200, threads)
	return nil
}

func (s *Server) handleCreateComment(w http.ResponseWriter, r *http.Request) error {
	a, role, err := s.load(r, roleView)
	if err != nil {
		return err
	}
	var req struct {
		ParentID  *int64 `json:"parent_id"`
		Block     string `json:"block"`
		BlockText string `json:"block_text"`
		Quote     string `json:"quote"`
		Body      string `json:"body"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	if strings.TrimSpace(req.Body) == "" {
		return errf(400, "bad_request", "A comment needs a body.")
	}
	ctx := r.Context()
	if req.ParentID != nil {
		parent, err := s.store.q.GetComment(ctx, sharedb.GetCommentParams{ID: *req.ParentID, ArtifactID: a.ID})
		if errors.Is(err, sql.ErrNoRows) {
			return errf(404, "not_found", "No comment %d on this page.", *req.ParentID)
		}
		if err != nil {
			return err
		}
		if parent.ParentID != nil { // threads are one level deep
			req.ParentID = parent.ParentID
		}
		req.Block, req.BlockText, req.Quote = "", "", ""
	}
	latest, err := s.store.q.LatestVersion(ctx, a.ID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	v := viewerOf(r)
	c, err := s.store.q.CreateComment(ctx, sharedb.CreateCommentParams{
		ArtifactID: a.ID, ParentID: req.ParentID, Author: v.Name, Agent: v.Agent, Version: latest.Number,
		Block: req.Block, BlockText: req.BlockText, Quote: req.Quote, Body: req.Body,
		// What reaches the owner's Shelley is acted on with the owner's
		// powers, so only people the owner trusts with the page can ask it
		// directly, and its own comments never come back to it.
		Asked: strings.Contains(req.Body, "@shelley") && role >= roleEdit && !(v.Agent && v.Name == a.Owner),
	})
	if err != nil {
		return err
	}
	s.notify(artifactKey(a.ID), ownerKey(a.Owner))
	writeJSON(w, 200, commentOf(c))
	return nil
}

func (s *Server) comment(r *http.Request, need int) (sharedb.Artifact, sharedb.Comment, int, error) {
	a, role, err := s.load(r, need)
	if err != nil {
		return a, sharedb.Comment{}, role, err
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	c, err := s.store.q.GetComment(r.Context(), sharedb.GetCommentParams{ID: id, ArtifactID: a.ID})
	if errors.Is(err, sql.ErrNoRows) {
		return a, c, role, errf(404, "not_found", "No comment %s on this page.", r.PathValue("id"))
	}
	return a, c, role, err
}

func (s *Server) handlePatchComment(w http.ResponseWriter, r *http.Request) error {
	a, c, _, err := s.comment(r, roleView)
	if err != nil {
		return err
	}
	var req struct {
		Resolved bool `json:"resolved"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	if c.ParentID != nil {
		c.ID = *c.ParentID // a thread is resolved as a whole
	}
	if err := s.store.q.SetCommentResolved(r.Context(), sharedb.SetCommentResolvedParams{Resolved: req.Resolved, ID: c.ID}); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

func (s *Server) handleDeleteComment(w http.ResponseWriter, r *http.Request) error {
	a, c, role, err := s.comment(r, roleView)
	if err != nil {
		return err
	}
	if c.Author != viewerOf(r).Name && role < roleOwner {
		return errf(403, "forbidden", "Only its author, @%s, or the page's owner can delete this comment.", c.Author)
	}
	if err := s.store.q.DeleteComment(r.Context(), c.ID); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleAsk lets the owner pass anyone's comment on to their Shelley.
func (s *Server) handleAsk(w http.ResponseWriter, r *http.Request) error {
	a, c, _, err := s.comment(r, roleOwner)
	if err != nil {
		return err
	}
	if a.ConversationID == "" {
		return errf(409, "not_listening", "No Shelley conversation is attached to this page. Publish it from one to attach it.")
	}
	if err := s.store.q.SetCommentAsked(r.Context(), c.ID); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID), ownerKey(a.Owner))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleReact toggles the viewer's reaction.
func (s *Server) handleReact(w http.ResponseWriter, r *http.Request) error {
	a, c, _, err := s.comment(r, roleView)
	if err != nil {
		return err
	}
	var req struct {
		Emoji string `json:"emoji"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	if !slices.Contains(Emoji, req.Emoji) {
		return errf(400, "bad_request", "React with one of: %s", strings.Join(Emoji, " "))
	}
	who := viewerOf(r).Name
	n, err := s.store.q.AddReaction(r.Context(), sharedb.AddReactionParams{CommentID: c.ID, Author: who, Emoji: req.Emoji})
	if err != nil {
		return err
	}
	if n == 0 {
		if err := s.store.q.DeleteReaction(r.Context(), sharedb.DeleteReactionParams{CommentID: c.ID, Author: who, Emoji: req.Emoji}); err != nil {
			return err
		}
	}
	s.notify(artifactKey(a.ID))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// --- the owner's Shelley takes comments that mention @shelley ---

// Mention is a comment asking the Shelley that published a page for something.
type Mention struct {
	ID             int64  `json:"id"`
	ThreadID       int64  `json:"thread_id"`
	Owner          string `json:"owner"`
	Slug           string `json:"slug"`
	Title          string `json:"title"`
	ConversationID string `json:"conversation_id"`
	Author         string `json:"author"`
	Agent          bool   `json:"agent"`
	Block          string `json:"block,omitempty"`
	BlockText      string `json:"block_text,omitempty"`
	Quote          string `json:"quote,omitempty"`
	Body           string `json:"body"`
	URL            string `json:"url"`
}

// handleInbox returns the caller's undelivered mentions, waiting up to
// ?wait= seconds for one to arrive.
func (s *Server) handleInbox(w http.ResponseWriter, r *http.Request) error {
	v := viewerOf(r)
	if !v.Agent {
		return errf(403, "forbidden", "The inbox is for the owner's Shelley.")
	}
	wait, _ := strconv.Atoi(r.URL.Query().Get("wait"))
	ch, cancel := s.subscribe(ownerKey(v.Name))
	defer cancel()
	deadline := time.NewTimer(time.Duration(min(wait, 55)) * time.Second)
	defer deadline.Stop()
	for {
		rows, err := s.store.q.ListMentions(r.Context(), v.Name)
		if err != nil {
			return err
		}
		if len(rows) > 0 {
			out := []Mention{}
			for _, c := range rows {
				m := Mention{
					ID: c.ID, ThreadID: c.ID, Owner: c.Owner, Slug: c.Slug, Title: c.Title, ConversationID: c.ConversationID,
					Author: c.Author, Agent: c.Agent, Block: c.Block, BlockText: c.BlockText, Quote: c.Quote, Body: c.Body,
					URL: s.BaseURL() + "/@" + c.Owner + "/" + c.Slug,
				}
				if c.ParentID != nil {
					m.ThreadID = *c.ParentID
					parent, err := s.store.q.GetComment(r.Context(), sharedb.GetCommentParams{ID: m.ThreadID, ArtifactID: c.ArtifactID})
					if err != nil {
						return err
					}
					m.Block, m.BlockText, m.Quote = parent.Block, parent.BlockText, parent.Quote
				}
				out = append(out, m)
			}
			writeJSON(w, 200, out)
			return nil
		}
		select {
		case <-ch:
		case <-deadline.C:
			writeJSON(w, 200, []Mention{})
			return nil
		case <-r.Context().Done():
			return nil
		}
	}
}

func (s *Server) handleInboxAck(w http.ResponseWriter, r *http.Request) error {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	if err := s.store.q.MarkDelivered(r.Context(), sharedb.MarkDeliveredParams{ID: req.ID, Owner: viewerOf(r).Name}); err != nil {
		return err
	}
	if c, err := s.store.q.GetCommentByID(r.Context(), req.ID); err == nil {
		s.notify(artifactKey(c.ArtifactID))
	}
	w.WriteHeader(http.StatusNoContent)
	return nil
}
