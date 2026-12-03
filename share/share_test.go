package share

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// world is a service with one door per named user.
type world struct {
	t   *testing.T
	srv *Server
}

func newWorld(t *testing.T) *world {
	store, err := OpenStore(context.Background(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close() })
	return &world{t, NewServer(store, func() string { return "https://share.test" })}
}

// call makes a request as an agent of the named user and decodes the answer.
func (w *world) call(user, method, path string, in, out any) *http.Response {
	w.t.Helper()
	return w.do(Viewer{Name: user, Agent: true}, false, nil, method, path, in, out)
}

func (w *world) do(v Viewer, browser bool, hdr map[string]string, method, path string, in, out any) *http.Response {
	w.t.Helper()
	var body strings.Builder
	if in != nil {
		json.NewEncoder(&body).Encode(in)
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body.String()))
	for k, val := range hdr {
		req.Header.Set(k, val)
	}
	rec := httptest.NewRecorder()
	w.srv.Handler(browser, func(*http.Request) (Viewer, error) { return v, nil }).ServeHTTP(rec, req)
	res := rec.Result()
	if out != nil {
		if err := json.NewDecoder(res.Body).Decode(out); err != nil {
			w.t.Fatalf("%s %s: %v", method, path, err)
		}
	}
	return res
}

func (w *world) publish(user string, req publishRequest) (artifactJSON, *http.Response) {
	w.t.Helper()
	var raw json.RawMessage
	res := w.call(user, "POST", "/api/artifacts", req, &raw)
	var a artifactJSON
	json.Unmarshal(raw, &a)
	return a, res
}

func onePage(content string) map[string][]byte {
	return map[string][]byte{"index.html": []byte(content)}
}

func TestAccess(t *testing.T) {
	w := newWorld(t)
	a, res := w.publish("ann", publishRequest{Title: "Plan B", Files: onePage("<p>one</p>")})
	if res.StatusCode != 200 || a.Slug != "plan-b" || a.Version != 1 || a.URL != "https://share.test/@ann/plan-b" {
		t.Fatalf("publish: %d %+v", res.StatusCode, a)
	}
	// Private: to anyone else it does not exist.
	if res := w.call("bob", "GET", "/api/a/ann/plan-b", nil, nil); res.StatusCode != 404 {
		t.Fatalf("stranger got %d", res.StatusCode)
	}
	if res := w.call("bob", "GET", "/c/@ann/plan-b/1/", nil, nil); res.StatusCode != 404 {
		t.Fatalf("stranger got content: %d", res.StatusCode)
	}
	// A viewer reads and comments, and cannot publish, share or delete.
	w.call("ann", "PUT", "/api/a/ann/plan-b/grants", map[string]string{"principal": "@bob", "role": "view"}, nil)
	var got artifactJSON
	if w.call("bob", "GET", "/api/a/ann/plan-b", nil, &got); got.Role != "view" || got.Grants != nil {
		t.Fatalf("viewer sees %+v", got)
	}
	for _, c := range []struct{ method, path string }{
		{"PUT", "/api/a/ann/plan-b/grants"}, {"DELETE", "/api/a/ann/plan-b"}, {"PATCH", "/api/a/ann/plan-b"},
	} {
		if res := w.call("bob", c.method, c.path, map[string]string{"principal": "eve", "role": "edit", "title": "x"}, nil); res.StatusCode != 403 {
			t.Errorf("viewer %s %s: %d", c.method, c.path, res.StatusCode)
		}
	}
	if _, res := w.publish("bob", publishRequest{Owner: "ann", Slug: "plan-b", Files: onePage("<p>mine</p>")}); res.StatusCode != 403 {
		t.Fatalf("viewer published: %d", res.StatusCode)
	}
	if res := w.call("bob", "POST", "/api/a/ann/plan-b/comments", map[string]string{"body": "hm"}, nil); res.StatusCode != 200 {
		t.Fatalf("viewer comment: %d", res.StatusCode)
	}
	// "everyone" lets a stranger view.
	w.call("ann", "PATCH", "/api/a/ann/plan-b", map[string]string{"access": "everyone"}, nil)
	if w.call("eve", "GET", "/api/a/ann/plan-b", nil, &got); got.Role != "view" {
		t.Fatalf("everyone: %+v", got)
	}
	var list []artifactJSON
	if w.call("eve", "GET", "/api/artifacts", nil, &list); len(list) != 1 {
		t.Fatalf("eve lists %d", len(list))
	}
}

func TestVersionsAndConflict(t *testing.T) {
	w := newWorld(t)
	w.publish("ann", publishRequest{Slug: "doc", Files: onePage("<p>one</p>")})
	w.call("ann", "PUT", "/api/a/ann/doc/grants", map[string]string{"principal": "bob", "role": "edit"}, nil)

	// An editor who has not read the page cannot overwrite it.
	_, res := w.publish("bob", publishRequest{Owner: "ann", Slug: "doc", Files: onePage("<p>bob</p>")})
	if res.StatusCode != 409 {
		t.Fatalf("unread publish: %d", res.StatusCode)
	}
	w.call("bob", "GET", "/api/a/ann/doc/files/index.html", nil, nil)
	a, res := w.publish("bob", publishRequest{Owner: "ann", Slug: "doc", Files: onePage("<p>bob</p>")})
	if res.StatusCode != 200 || a.Version != 2 {
		t.Fatalf("read then publish: %d %+v", res.StatusCode, a)
	}
	// Now the owner is the one behind.
	if _, res := w.publish("ann", publishRequest{Slug: "doc", Files: onePage("<p>ann again</p>")}); res.StatusCode != 409 {
		t.Fatalf("owner over unread: %d", res.StatusCode)
	}
	if a, _ := w.publish("ann", publishRequest{Slug: "doc", Files: onePage("<p>ann again</p>"), Replace: true}); a.Version != 3 {
		t.Fatalf("replace: %+v", a)
	}
	if _, res := w.publish("ann", publishRequest{Slug: "doc", Files: onePage("<p>ann again</p>")}); res.StatusCode != 409 {
		t.Fatalf("unchanged publish: %d", res.StatusCode)
	}
	var out struct{ Version int64 }
	if w.call("ann", "POST", "/api/a/ann/doc/restore", map[string]int64{"version": 1}, &out); out.Version != 4 {
		t.Fatalf("restore: %+v", out)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/a/ann/doc/files/index.html", nil)
	w.srv.Handler(false, func(*http.Request) (Viewer, error) { return Viewer{Name: "ann"}, nil }).ServeHTTP(rec, req)
	if rec.Body.String() != "<p>one</p>" {
		t.Fatalf("restored content: %q", rec.Body)
	}
}

func TestContentIsSandboxed(t *testing.T) {
	w := newWorld(t)
	w.publish("ann", publishRequest{Slug: "doc", Files: map[string][]byte{
		"index.html": []byte("<body><p>hi</p></body>"), "notes.md": []byte("# Notes\n\n<script>alert(1)</script>\n"), "evil.svg": []byte("<svg/>"),
	}})
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		w.srv.Handler(true, func(*http.Request) (Viewer, error) { return Viewer{Name: "ann"}, nil }).
			ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec
	}
	for _, p := range []string{"", "notes.md", "evil.svg"} {
		rec := get("/c/@ann/doc/1/" + p)
		if csp := rec.Header().Get("Content-Security-Policy"); rec.Code != 200 || !strings.HasPrefix(csp, "sandbox ") || strings.Contains(csp, "allow-same-origin") {
			t.Errorf("%q: %d, CSP %q", p, rec.Code, csp)
		}
	}
	if body := get("/c/@ann/doc/1/").Body.String(); body != `<body><p>hi</p><script src="/static/anchor.js"></script></body>` {
		t.Errorf("html: %s", body)
	}
	if body := get("/c/@ann/doc/1/notes.md").Body.String(); !strings.Contains(body, "<h1") || strings.Contains(body, "<script>alert") {
		t.Errorf("markdown: %s", body)
	}

	// A browser's API calls must come from the service's own pages; a shared
	// page's requests are cross-site.
	v := Viewer{Name: "ann"}
	for site, want := range map[string]int{"cross-site": 403, "": 403, "same-origin": 204} {
		res := w.do(v, true, map[string]string{"Sec-Fetch-Site": site}, "DELETE", "/api/a/ann/doc/grants/x", nil, nil)
		if site == "same-origin" {
			want = 200
		}
		if res.StatusCode != want {
			t.Errorf("Sec-Fetch-Site %q: %d", site, res.StatusCode)
		}
	}
}

func TestCommentsAndMentions(t *testing.T) {
	w := newWorld(t)
	w.publish("ann", publishRequest{Slug: "doc", ConversationID: "c1", Files: onePage("<p>one</p>")})
	w.call("ann", "PUT", "/api/a/ann/doc/grants", map[string]string{"principal": "bob", "role": "view"}, nil)
	w.call("ann", "PUT", "/api/a/ann/doc/grants", map[string]string{"principal": "cat", "role": "edit"}, nil)
	human := func(name string) Viewer { return Viewer{Name: name} }
	same := map[string]string{"Sec-Fetch-Site": "same-origin"}

	var c1, c2, c3, r1 commentJSON
	w.do(human("bob"), true, same, "POST", "/api/a/ann/doc/comments", map[string]any{"block": "p-1", "quote": "one", "body": "@shelley make it two"}, &c1)
	w.do(human("cat"), true, same, "POST", "/api/a/ann/doc/comments", map[string]any{"body": "@shelley add a title"}, &c2)
	w.call("ann", "POST", "/api/a/ann/doc/comments", map[string]any{"body": "note to self @shelley"}, &c3)
	w.do(human("ann"), true, same, "POST", "/api/a/ann/doc/comments", map[string]any{"parent_id": c1.ID, "body": "@shelley do it"}, &r1)

	// A viewer's request waits for the owner; an editor's and the owner's go
	// through; the owner's own agent is never told what it wrote itself.
	if c1.Asked || !c2.Asked || c3.Asked || !r1.Asked {
		t.Fatalf("asked: %v %v %v %v", c1.Asked, c2.Asked, c3.Asked, r1.Asked)
	}
	var inbox []Mention
	w.call("ann", "GET", "/api/inbox", nil, &inbox)
	if len(inbox) != 2 || inbox[0].ID != c2.ID || inbox[1].ThreadID != c1.ID || inbox[1].Quote != "one" || inbox[1].ConversationID != "c1" {
		t.Fatalf("inbox: %+v", inbox)
	}
	if res := w.call("bob", "POST", "/api/a/ann/doc/comments/1/ask", nil, nil); res.StatusCode != 403 {
		t.Fatalf("viewer asked: %d", res.StatusCode)
	}
	w.call("ann", "POST", "/api/a/ann/doc/comments/1/ask", nil, nil)
	for _, m := range inbox {
		w.call("ann", "POST", "/api/inbox/ack", map[string]int64{"id": m.ID}, nil)
	}
	if w.call("ann", "GET", "/api/inbox", nil, &inbox); len(inbox) != 1 || inbox[0].ID != c1.ID {
		t.Fatalf("after the owner passed it on: %+v", inbox)
	}
	// Nobody else can drain or read the owner's inbox.
	w.call("bob", "POST", "/api/inbox/ack", map[string]int64{"id": c1.ID}, nil)
	var bobs []Mention
	if w.call("bob", "GET", "/api/inbox", nil, &bobs); len(bobs) != 0 {
		t.Fatalf("bob's inbox: %+v", bobs)
	}
	if w.call("ann", "GET", "/api/inbox", nil, &inbox); len(inbox) != 1 {
		t.Fatalf("bob drained ann's inbox")
	}

	// Threads, reactions, resolving, deleting.
	w.call("bob", "POST", "/api/a/ann/doc/comments/2/reactions", map[string]string{"emoji": "👍"}, nil)
	w.call("cat", "PATCH", "/api/a/ann/doc/comments/4", map[string]bool{"resolved": true}, nil) // via the reply
	var threads []commentJSON
	w.call("bob", "GET", "/api/a/ann/doc/comments", nil, &threads)
	if len(threads) != 3 || !threads[0].Resolved || len(threads[0].Replies) != 1 || len(threads[1].Reactions) != 1 || threads[1].Reactions[0].By[0] != "bob" {
		t.Fatalf("threads: %+v", threads)
	}
	if res := w.call("bob", "DELETE", "/api/a/ann/doc/comments/2", nil, nil); res.StatusCode != 403 {
		t.Fatalf("bob deleted cat's comment: %d", res.StatusCode)
	}
	if res := w.call("ann", "DELETE", "/api/a/ann/doc/comments/2", nil, nil); res.StatusCode != 204 {
		t.Fatalf("owner delete: %d", res.StatusCode)
	}
}

func TestLinkTailnetLogin(t *testing.T) {
	w := newWorld(t)
	w.publish("ann", publishRequest{Slug: "doc", Files: onePage("<p>one</p>")})
	ctx := context.Background()
	v, err := w.srv.Resolve(ctx, "ann@example.com")
	if err != nil || v.Name != "ann@example.com" {
		t.Fatalf("unlinked: %+v %v", v, err)
	}
	same := map[string]string{"Sec-Fetch-Site": "none"}
	if res := w.do(v, true, same, "POST", "/api/link", nil, nil); res.StatusCode != 403 {
		t.Fatalf("browser minted a link: %d", res.StatusCode)
	}
	var out struct{ URL string }
	w.call("ann", "POST", "/api/link", nil, &out)
	path := strings.TrimPrefix(out.URL, "https://share.test")
	if res := w.do(v, true, same, "GET", path, nil, nil); res.StatusCode != http.StatusSeeOther {
		t.Fatalf("link: %d", res.StatusCode)
	}
	if res := w.do(v, true, same, "GET", path, nil, nil); res.StatusCode != 404 {
		t.Fatalf("code reused: %d", res.StatusCode)
	}
	if v, _ = w.srv.Resolve(ctx, "ann@example.com"); v.Name != "ann" {
		t.Fatalf("linked: %+v", v)
	}
	var a artifactJSON
	if w.do(v, true, map[string]string{"Sec-Fetch-Site": "same-origin"}, "GET", "/api/a/ann/doc", nil, &a); a.Role != "owner" {
		t.Fatalf("linked browser is %q", a.Role)
	}
}
