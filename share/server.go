package share

import (
	"context"
	"crypto/rand"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"shelley.exe.dev/share/sharedb"
)

//go:embed web
var webFS embed.FS

// Viewer is who a request comes from.
type Viewer struct {
	// Name is how the viewer is known: a UNIX username of this host, or a
	// tailnet login that has not been linked to one.
	Name string
	// Login is the tailnet login behind a browser request, if any.
	Login string
	// Agent is true for requests over the Unix socket (a Shelley or a CLI),
	// false for a person in a browser.
	Agent bool
}

func (v Viewer) principals() []string {
	if v.Login != "" && v.Login != v.Name {
		return []string{v.Name, v.Login}
	}
	return []string{v.Name}
}

// Server serves the API, the viewer shell and the shared content.
type Server struct {
	store *Store
	// Identify names the caller of a request, or fails.
	identify func(*http.Request) (Viewer, error)
	// BaseURL is where browsers reach the service, e.g. https://share-host.tailnet.ts.net.
	BaseURL func() string

	mu   sync.Mutex
	subs map[string]map[chan struct{}]struct{}
}

// NewServer returns a Server. identify must resolve tailnet logins that
// were linked to UNIX users itself, with (*Server).Resolve.
func NewServer(store *Store, baseURL func() string) *Server {
	return &Server{store: store, BaseURL: baseURL, subs: map[string]map[chan struct{}]struct{}{}}
}

// Resolve turns a tailnet login into a Viewer, using the linked UNIX user if any.
func (s *Server) Resolve(ctx context.Context, login string) (Viewer, error) {
	name, err := s.store.q.GetLink(ctx, login)
	if errors.Is(err, sql.ErrNoRows) {
		return Viewer{Name: login, Login: login}, nil
	}
	return Viewer{Name: name, Login: login}, err
}

// --- change notification ---

func (s *Server) notify(keys ...string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, k := range keys {
		for ch := range s.subs[k] {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
}

func (s *Server) subscribe(key string) (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	if s.subs[key] == nil {
		s.subs[key] = map[chan struct{}]struct{}{}
	}
	s.subs[key][ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.subs[key], ch)
		s.mu.Unlock()
	}
}

func artifactKey(id int64) string { return "a:" + strconv.FormatInt(id, 10) }
func ownerKey(name string) string { return "u:" + name }

// --- errors ---

type apiError struct {
	Status int    `json:"-"`
	Code   string `json:"code"`
	Msg    string `json:"error"`
}

func (e *apiError) Error() string { return e.Msg }

func errf(status int, code, format string, a ...any) *apiError {
	return &apiError{Status: status, Code: code, Msg: fmt.Sprintf(format, a...)}
}

var errNotFound = errf(http.StatusNotFound, "not_found", "No such page, or it is not shared with you. Ask its owner to share it.")

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, err error) {
	var ae *apiError
	if !errors.As(err, &ae) {
		ae = errf(http.StatusInternalServerError, "internal", "%v", err)
	}
	writeJSON(w, ae.Status, ae)
}

// --- routing ---

type ctxKey struct{}

func viewerOf(r *http.Request) Viewer { return r.Context().Value(ctxKey{}).(Viewer) }

// Handler returns the HTTP handler for one door. browser says whether the
// callers are browsers, which get the cross-site checks; identify names the
// caller.
func (s *Server) Handler(browser bool, identify func(*http.Request) (Viewer, error)) http.Handler {
	mux := http.NewServeMux()
	api := func(pattern string, fn func(http.ResponseWriter, *http.Request) error) {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			if err := fn(w, r); err != nil {
				writeErr(w, err)
			}
		})
	}
	api("GET /api/me", s.handleMe)
	api("POST /api/link", s.handleMintLink)
	api("GET /api/artifacts", s.handleList)
	api("POST /api/artifacts", s.handlePublish)
	api("GET /api/inbox", s.handleInbox)
	api("POST /api/inbox/ack", s.handleInboxAck)
	api("GET /api/a/{owner}/{slug}", s.handleGet)
	api("PATCH /api/a/{owner}/{slug}", s.handlePatch)
	api("DELETE /api/a/{owner}/{slug}", s.handleDelete)
	api("GET /api/a/{owner}/{slug}/events", s.handleEvents)
	api("POST /api/a/{owner}/{slug}/status", s.handleStatus)
	api("GET /api/a/{owner}/{slug}/versions", s.handleVersions)
	api("POST /api/a/{owner}/{slug}/restore", s.handleRestore)
	api("GET /api/a/{owner}/{slug}/files/{path...}", s.handleFile)
	api("PUT /api/a/{owner}/{slug}/grants", s.handleSetGrant)
	api("DELETE /api/a/{owner}/{slug}/grants/{principal}", s.handleDeleteGrant)
	api("GET /api/a/{owner}/{slug}/comments", s.handleComments)
	api("POST /api/a/{owner}/{slug}/comments", s.handleCreateComment)
	api("PATCH /api/a/{owner}/{slug}/comments/{id}", s.handlePatchComment)
	api("DELETE /api/a/{owner}/{slug}/comments/{id}", s.handleDeleteComment)
	api("POST /api/a/{owner}/{slug}/comments/{id}/reactions", s.handleReact)
	api("POST /api/a/{owner}/{slug}/comments/{id}/ask", s.handleAsk)
	api("GET /c/{owner}/{slug}/{version}/{path...}", s.handleContent)
	api("GET /link", s.handleLink)

	static, _ := fs.Sub(webFS, "web")
	files := http.StripPrefix("/static/", http.FileServerFS(static))
	mux.HandleFunc("GET /static/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		files.ServeHTTP(w, r)
	})
	shell := func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' data:; frame-ancestors 'none'")
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeFileFS(w, r, static, "shell.html")
	}
	// The dashboard at /, and a page's viewer at /@owner/slug.
	mux.HandleFunc("GET /", func(w http.ResponseWriter, r *http.Request) {
		parts := strings.Split(r.URL.Path, "/")
		if r.URL.Path != "/" && (len(parts) != 3 || !strings.HasPrefix(parts[1], "@") || parts[2] == "") {
			http.NotFound(w, r)
			return
		}
		shell(w, r)
	})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if browser && (strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/link") {
			// Shared pages run scripts in a sandboxed frame served from this
			// host. Nothing they send may act as the person looking at them:
			// their requests are cross-site, and are refused here.
			site := r.Header.Get("Sec-Fetch-Site")
			if site != "same-origin" && site != "none" {
				writeErr(w, errf(http.StatusForbidden, "cross_site", "Cross-site requests are not accepted."))
				return
			}
		}
		v, err := identify(r)
		if err != nil {
			writeErr(w, errf(http.StatusForbidden, "forbidden", "%v", err))
			return
		}
		mux.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), ctxKey{}, v)))
	})
}

// --- access ---

const (
	roleNone = iota
	roleView
	roleEdit
	roleOwner
)

var roleNames = []string{"", "view", "edit", "owner"}

// role is what v may do with a. q is the transaction to read in, if any:
// the store has one connection, so a read outside it would wait forever.
func role(ctx context.Context, q *sharedb.Queries, v Viewer, a sharedb.Artifact) (int, error) {
	if a.Owner == v.Name {
		return roleOwner, nil
	}
	grants, err := q.ListGrants(ctx, a.ID)
	if err != nil {
		return roleNone, err
	}
	role := roleNone
	if a.Access == "everyone" {
		role = roleView
	}
	for _, g := range grants {
		if slices.Contains(v.principals(), g.Principal) {
			role = max(role, slices.Index(roleNames, g.Role))
		}
	}
	return role, nil
}

// load finds the artifact a request names and checks the viewer has at least need.
func (s *Server) load(r *http.Request, need int) (sharedb.Artifact, int, error) {
	owner := strings.TrimPrefix(r.PathValue("owner"), "@")
	a, err := s.store.q.GetArtifact(r.Context(), sharedb.GetArtifactParams{Owner: owner, Slug: r.PathValue("slug")})
	if errors.Is(err, sql.ErrNoRows) {
		return a, roleNone, errNotFound
	}
	if err != nil {
		return a, roleNone, err
	}
	role, err := role(r.Context(), s.store.q, viewerOf(r), a)
	if err != nil {
		return a, role, err
	}
	if role == roleNone {
		return a, role, errNotFound
	}
	if role < need {
		return a, role, errf(http.StatusForbidden, "forbidden",
			"You can %s @%s/%s, and this needs %s access. Ask @%s to change your role.",
			roleNames[role], a.Owner, a.Slug, roleNames[need], a.Owner)
	}
	return a, role, nil
}

// --- artifacts ---

type artifactJSON struct {
	Owner       string          `json:"owner"`
	Slug        string          `json:"slug"`
	Title       string          `json:"title"`
	Description string          `json:"description"`
	Access      string          `json:"access"`
	Role        string          `json:"role"`
	Version     int64           `json:"version"`
	Status      json.RawMessage `json:"status,omitempty"`
	Listening   bool            `json:"listening"`
	Comments    int             `json:"open_comments"`
	URL         string          `json:"url"`
	UpdatedAt   time.Time       `json:"updated_at"`
	Grants      []sharedb.Grant `json:"grants,omitempty"`
}

func (s *Server) describe(ctx context.Context, a sharedb.Artifact, role int) (artifactJSON, error) {
	out := artifactJSON{
		Owner: a.Owner, Slug: a.Slug, Title: a.Title, Description: a.Description, Access: a.Access,
		Role: roleNames[role], Listening: a.ConversationID != "", UpdatedAt: a.UpdatedAt,
		URL: s.BaseURL() + "/@" + a.Owner + "/" + a.Slug,
	}
	if a.Status != "" {
		out.Status = json.RawMessage(a.Status)
	}
	v, err := s.store.q.LatestVersion(ctx, a.ID)
	if err == nil {
		out.Version = v.Number
	} else if !errors.Is(err, sql.ErrNoRows) {
		return out, err
	}
	comments, err := s.store.q.ListComments(ctx, a.ID)
	if err != nil {
		return out, err
	}
	for _, c := range comments {
		if c.ParentID == nil && !c.Resolved {
			out.Comments++
		}
	}
	if role == roleOwner {
		if out.Grants, err = s.store.q.ListGrants(ctx, a.ID); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) error {
	v := viewerOf(r)
	writeJSON(w, 200, map[string]any{"name": v.Name, "login": v.Login, "agent": v.Agent, "base_url": s.BaseURL()})
	return nil
}

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) error {
	v := viewerOf(r)
	rows, err := s.store.q.ListArtifacts(r.Context(), v.principals())
	if err != nil {
		return err
	}
	out := []artifactJSON{}
	for _, a := range rows {
		role, err := role(r.Context(), s.store.q, v, a)
		if err != nil {
			return err
		}
		d, err := s.describe(r.Context(), a, role)
		if err != nil {
			return err
		}
		d.Grants = nil
		out = append(out, d)
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) handleGet(w http.ResponseWriter, r *http.Request) error {
	a, role, err := s.load(r, roleView)
	if err != nil {
		return err
	}
	d, err := s.describe(r.Context(), a, role)
	if err != nil {
		return err
	}
	writeJSON(w, 200, d)
	return nil
}

var slugRE = regexp.MustCompile(`[^a-z0-9]+`)

// Slugify turns a title into the short name used in a page's address.
func Slugify(s string) string {
	return strings.Trim(slugRE.ReplaceAllString(strings.ToLower(s), "-"), "-")
}

type publishRequest struct {
	Owner          string            `json:"owner"` // default: the caller
	Slug           string            `json:"slug"`  // default: from the title
	Title          string            `json:"title"`
	Description    string            `json:"description"`
	Message        string            `json:"message"`
	ConversationID string            `json:"conversation_id"`
	Files          map[string][]byte `json:"files"` // path -> content; empty opens a "working on it" page
	// Replace publishes even over a version the caller has not read.
	Replace bool `json:"replace"`
}

const maxPublish = 64 << 20

func (s *Server) handlePublish(w http.ResponseWriter, r *http.Request) error {
	v := viewerOf(r)
	var req publishRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPublish)).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	if req.Owner == "" {
		req.Owner = v.Name
	}
	if req.Slug == "" {
		req.Slug = Slugify(req.Title)
	}
	if req.Slug == "" || req.Slug != Slugify(req.Slug) {
		return errf(400, "bad_request", "Give a title, or a slug of lowercase letters, digits and dashes.")
	}
	for p := range req.Files {
		if !fs.ValidPath(p) || p == "." {
			return errf(400, "bad_request", "Bad file path %q: use relative paths inside the page's folder.", p)
		}
	}
	ctx := r.Context()
	var a sharedb.Artifact
	var created bool
	err := s.store.tx(ctx, func(q *sharedb.Queries, _ *sql.Tx) error {
		var err error
		a, err = q.GetArtifact(ctx, sharedb.GetArtifactParams{Owner: req.Owner, Slug: req.Slug})
		switch {
		case errors.Is(err, sql.ErrNoRows):
			if req.Owner != v.Name {
				return errNotFound
			}
			if req.Title == "" {
				req.Title = req.Slug
			}
			created = true
			a, err = q.CreateArtifact(ctx, sharedb.CreateArtifactParams{
				Owner: req.Owner, Slug: req.Slug, Title: req.Title, Description: req.Description, ConversationID: req.ConversationID,
			})
			if err != nil {
				return err
			}
		case err != nil:
			return err
		default:
			role, err := role(ctx, q, v, a)
			if err != nil {
				return err
			}
			if role == roleNone {
				return errNotFound
			}
			if role < roleEdit {
				return errf(403, "forbidden", "You can view @%s/%s but not change it. Ask @%s for edit access, or publish your own copy under another slug.", a.Owner, a.Slug, a.Owner)
			}
			if req.Title != "" {
				a.Title = req.Title
			}
			if req.Description != "" {
				a.Description = req.Description
			}
			// The conversation that listens for @shelley stays with the owner's side.
			if req.ConversationID != "" && a.Owner == v.Name {
				a.ConversationID = req.ConversationID
			}
		}
		if len(req.Files) == 0 {
			if !created {
				return errf(400, "bad_request", "No files to publish.")
			}
			return nil
		}
		latest, err := q.LatestVersion(ctx, a.ID)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if !req.Replace && latest.Number > 0 {
			seen, err := q.GetSeen(ctx, sharedb.GetSeenParams{ArtifactID: a.ID, Principal: v.Name})
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
				return err
			}
			if seen < latest.Number {
				return errf(409, "conflict",
					"@%s/%s is at version %d, by %s, which you have not read. Read it with `shelley share read @%s/%s`, carry your change over, and publish again; or pass -replace to overwrite it.",
					a.Owner, a.Slug, latest.Number, latest.Author, a.Owner, a.Slug)
			}
		}
		manifest := map[string]string{}
		for p, data := range req.Files {
			if manifest[p], err = s.store.putBlob(data); err != nil {
				return err
			}
		}
		mj, _ := json.Marshal(manifest)
		if string(mj) == latest.Manifest {
			return errf(409, "unchanged", "Nothing changed: this is the same as version %d.", latest.Number)
		}
		nv, err := q.CreateVersion(ctx, sharedb.CreateVersionParams{
			ArtifactID: a.ID, Author: v.Name, Agent: v.Agent, Message: req.Message, Manifest: string(mj),
		})
		if err != nil {
			return err
		}
		if err := q.SetSeen(ctx, sharedb.SetSeenParams{ArtifactID: a.ID, Principal: v.Name, Version: nv.Number}); err != nil {
			return err
		}
		a.Status = "" // a publish ends "working on it"
		return q.UpdateArtifact(ctx, updateParams(a))
	})
	if err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	d, err := s.describe(ctx, a, roleOwner)
	if err != nil {
		return err
	}
	d.Grants = nil
	writeJSON(w, 200, d)
	return nil
}

func updateParams(a sharedb.Artifact) sharedb.UpdateArtifactParams {
	return sharedb.UpdateArtifactParams{
		Title: a.Title, Description: a.Description, Access: a.Access,
		ConversationID: a.ConversationID, Status: a.Status, ID: a.ID,
	}
}

func (s *Server) handlePatch(w http.ResponseWriter, r *http.Request) error {
	a, role, err := s.load(r, roleEdit)
	if err != nil {
		return err
	}
	var req struct{ Title, Description, Access *string }
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	if req.Title != nil && *req.Title != "" {
		a.Title = *req.Title
	}
	if req.Description != nil {
		a.Description = *req.Description
	}
	if req.Access != nil {
		if role < roleOwner {
			return errf(403, "forbidden", "Only the owner, @%s, decides who can open this.", a.Owner)
		}
		if *req.Access != "restricted" && *req.Access != "everyone" {
			return errf(400, "bad_request", "access is restricted or everyone")
		}
		a.Access = *req.Access
	}
	if err := s.store.q.UpdateArtifact(r.Context(), updateParams(a)); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	return s.handleGet(w, r)
}

func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleOwner)
	if err != nil {
		return err
	}
	if err := s.store.q.DeleteArtifact(r.Context(), a.ID); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	w.WriteHeader(http.StatusNoContent)
	return nil
}

// handleStatus records what the agent says it is doing; the open tabs show it.
func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleEdit)
	if err != nil {
		return err
	}
	var req struct {
		Text string `json:"text"` // empty: done
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	type status struct {
		Text  string    `json:"text"`
		Done  []string  `json:"done"`
		Since time.Time `json:"since"`
		By    string    `json:"by"`
	}
	if req.Text == "" {
		a.Status = ""
	} else {
		st := status{Since: time.Now().UTC(), By: viewerOf(r).Name, Done: []string{}}
		if a.Status != "" {
			var old status
			if err := json.Unmarshal([]byte(a.Status), &old); err != nil {
				return err
			}
			st.Since, st.Done = old.Since, append(old.Done, old.Text)
		}
		st.Text = req.Text
		b, _ := json.Marshal(st)
		a.Status = string(b)
	}
	if err := s.store.q.UpdateArtifact(r.Context(), updateParams(a)); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	writeJSON(w, 200, map[string]any{"viewers": s.watchers(a.ID)})
	return nil
}

func (s *Server) watchers(id int64) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.subs[artifactKey(id)])
}

// handleEvents is a server-sent event stream: one "change" whenever anything
// about the artifact changes. Clients then fetch what they show.
func (s *Server) handleEvents(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleView)
	if err != nil {
		return err
	}
	ch, cancel := s.subscribe(artifactKey(a.ID))
	defer cancel()
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	rc := http.NewResponseController(w)
	fmt.Fprint(w, ": ok\n\n")
	rc.Flush()
	keepalive := time.NewTicker(25 * time.Second)
	defer keepalive.Stop()
	for {
		select {
		case <-r.Context().Done():
			return nil
		case <-ch:
			fmt.Fprint(w, "event: change\ndata: {}\n\n")
		case <-keepalive.C:
			fmt.Fprint(w, ": keepalive\n\n")
		}
		if err := rc.Flush(); err != nil {
			return nil
		}
	}
}

// --- versions ---

type versionJSON struct {
	Number    int64     `json:"number"`
	Author    string    `json:"author"`
	Agent     bool      `json:"agent"`
	Message   string    `json:"message"`
	Files     []string  `json:"files"`
	CreatedAt time.Time `json:"created_at"`
}

func manifestOf(v sharedb.Version) (map[string]string, error) {
	m := map[string]string{}
	return m, json.Unmarshal([]byte(v.Manifest), &m)
}

func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleView)
	if err != nil {
		return err
	}
	rows, err := s.store.q.ListVersions(r.Context(), a.ID)
	if err != nil {
		return err
	}
	out := []versionJSON{}
	for _, v := range rows {
		m, err := manifestOf(v)
		if err != nil {
			return err
		}
		files := make([]string, 0, len(m))
		for p := range m {
			files = append(files, p)
		}
		slices.Sort(files)
		out = append(out, versionJSON{v.Number, v.Author, v.Agent, v.Message, files, v.CreatedAt})
	}
	writeJSON(w, 200, out)
	return nil
}

func (s *Server) handleRestore(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleEdit)
	if err != nil {
		return err
	}
	var req struct {
		Version int64 `json:"version"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	old, err := s.store.q.GetVersion(r.Context(), sharedb.GetVersionParams{ArtifactID: a.ID, Number: req.Version})
	if errors.Is(err, sql.ErrNoRows) {
		return errf(404, "not_found", "@%s/%s has no version %d.", a.Owner, a.Slug, req.Version)
	}
	if err != nil {
		return err
	}
	v := viewerOf(r)
	nv, err := s.store.q.CreateVersion(r.Context(), sharedb.CreateVersionParams{
		ArtifactID: a.ID, Author: v.Name, Agent: v.Agent, Message: fmt.Sprintf("Restored version %d", old.Number), Manifest: old.Manifest,
	})
	if err != nil {
		return err
	}
	if err := s.store.q.UpdateArtifact(r.Context(), updateParams(a)); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	writeJSON(w, 200, map[string]any{"version": nv.Number})
	return nil
}

// version returns the numbered version, or the latest for 0 or "latest".
func (s *Server) version(ctx context.Context, a sharedb.Artifact, spec string) (sharedb.Version, error) {
	var v sharedb.Version
	var err error
	if spec == "" || spec == "latest" {
		v, err = s.store.q.LatestVersion(ctx, a.ID)
	} else {
		n, perr := strconv.ParseInt(spec, 10, 64)
		if perr != nil {
			return v, errf(400, "bad_request", "Bad version %q.", spec)
		}
		v, err = s.store.q.GetVersion(ctx, sharedb.GetVersionParams{ArtifactID: a.ID, Number: n})
	}
	if errors.Is(err, sql.ErrNoRows) {
		return v, errf(404, "not_found", "@%s/%s has no version %s.", a.Owner, a.Slug, spec)
	}
	return v, err
}

// handleFile returns one published file as it was uploaded.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleView)
	if err != nil {
		return err
	}
	v, err := s.version(r.Context(), a, r.URL.Query().Get("version"))
	if err != nil {
		return err
	}
	m, err := manifestOf(v)
	if err != nil {
		return err
	}
	sum, ok := m[r.PathValue("path")]
	if !ok {
		return errf(404, "not_found", "Version %d has no file %q.", v.Number, r.PathValue("path"))
	}
	data, err := s.store.blob(sum)
	if err != nil {
		return err
	}
	if err := s.store.q.SetSeen(r.Context(), sharedb.SetSeenParams{ArtifactID: a.ID, Principal: viewerOf(r).Name, Version: v.Number}); err != nil {
		return err
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Write(data)
	return nil
}

// --- grants ---

func (s *Server) handleSetGrant(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleOwner)
	if err != nil {
		return err
	}
	var g sharedb.SetGrantParams
	if err := json.NewDecoder(r.Body).Decode(&g); err != nil {
		return errf(400, "bad_request", "%v", err)
	}
	g.ArtifactID, g.Principal = a.ID, strings.TrimPrefix(strings.TrimSpace(g.Principal), "@")
	if g.Principal == "" || g.Principal == a.Owner || (g.Role != "view" && g.Role != "edit") {
		return errf(400, "bad_request", "Name a user of this host or a tailnet login other than the owner, with role view or edit.")
	}
	if err := s.store.q.SetGrant(r.Context(), g); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	return s.handleGet(w, r)
}

func (s *Server) handleDeleteGrant(w http.ResponseWriter, r *http.Request) error {
	a, _, err := s.load(r, roleOwner)
	if err != nil {
		return err
	}
	if err := s.store.q.DeleteGrant(r.Context(), sharedb.DeleteGrantParams{ArtifactID: a.ID, Principal: r.PathValue("principal")}); err != nil {
		return err
	}
	s.notify(artifactKey(a.ID))
	return s.handleGet(w, r)
}

// --- linking a tailnet login to a UNIX user ---

func (s *Server) handleMintLink(w http.ResponseWriter, r *http.Request) error {
	v := viewerOf(r)
	if !v.Agent {
		return errf(403, "forbidden", "Run `shelley share link` in a terminal on the host; it prints a link to open here.")
	}
	code := rand.Text()
	if err := s.store.q.CreateLinkCode(r.Context(), sharedb.CreateLinkCodeParams{
		Code: code, Username: v.Name, ExpiresAt: time.Now().UTC().Add(10 * time.Minute),
	}); err != nil {
		return err
	}
	writeJSON(w, 200, map[string]string{"url": s.BaseURL() + "/link?code=" + code})
	return nil
}

func (s *Server) handleLink(w http.ResponseWriter, r *http.Request) error {
	v := viewerOf(r)
	if v.Login == "" {
		return errf(400, "bad_request", "Open this link in a browser on the tailnet.")
	}
	name, err := s.store.q.TakeLinkCode(r.Context(), r.URL.Query().Get("code"))
	if errors.Is(err, sql.ErrNoRows) {
		return errf(404, "not_found", "This link was used already or has expired. Run `shelley share link` again.")
	}
	if err != nil {
		return err
	}
	if err := s.store.q.SetLink(r.Context(), sharedb.SetLinkParams{Login: v.Login, Username: name}); err != nil {
		return err
	}
	http.Redirect(w, r, "/", http.StatusSeeOther)
	return nil
}
