package sharing

import (
	"context"
	"testing"
	"time"
)

// A page opened before there is anything on it says what is being done.
func TestHanded(t *testing.T) {
	ctx := context.Background()
	h, ann := host(t)
	if _, err := h.Publish(ctx, "Plan", "c1", map[string]string{"index.html": "<p>x</p>"}); err != nil {
		t.Fatal(err)
	}
	if err := h.c.Do(ctx, "POST", "/api/a/ann/plan/comments", map[string]any{"body": "What did it cost?", "research": true}, nil); err != nil {
		t.Fatal(err)
	}
	if err := h.Handed(ctx, "ann", "plan", 1); err != nil {
		t.Fatal(err)
	}
	var threads []struct{ Handed bool }
	if err := ann.Do(ctx, "GET", "/api/a/ann/plan/comments", nil, &threads); err != nil {
		t.Fatal(err)
	}
	if len(threads) != 1 || !threads[0].Handed {
		t.Fatalf("threads: %+v", threads)
	}
}

// News for the user is handed over once.
func TestNotices(t *testing.T) {
	ctx := context.Background()
	h, people := hostAnd(t)
	if _, err := h.Publish(ctx, "Plan", "c1", map[string]string{"index.html": "<p>x</p>"}); err != nil {
		t.Fatal(err)
	}
	if err := people("ann").Do(ctx, "PUT", "/api/a/ann/plan/grants", map[string]string{"principal": "bob", "role": "view"}, nil); err != nil {
		t.Fatal(err)
	}
	if err := people("bob").Do(ctx, "POST", "/api/a/ann/plan/comments", map[string]string{"body": "Looks right."}, nil); err != nil {
		t.Fatal(err)
	}
	notices, err := h.Notices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(notices) != 1 || notices[0].Text() != "@bob commented on “Plan”" || notices[0].Body != "Looks right." || notices[0].URL == "" {
		t.Fatalf("notices: %+v", notices)
	}
	if err := h.Pushed(ctx, notices[0]); err != nil {
		t.Fatal(err)
	}
	// Nothing is left: the next wait is cut short by its own deadline.
	short, cancel := context.WithTimeout(ctx, 200*time.Millisecond)
	defer cancel()
	if again, err := h.Notices(short); err == nil {
		t.Fatalf("handed over twice: %+v", again)
	}
}

// The pages of a conversation are those it published.
func TestPagesOf(t *testing.T) {
	ctx := context.Background()
	h, _ := host(t)
	if _, err := h.Publish(ctx, "Quarterly numbers", "c1", map[string]string{"index.html": "<p>one</p>"}); err != nil {
		t.Fatal(err)
	}
	raw, err := h.PagesOf(ctx, "c1", "c2")
	if err != nil {
		t.Fatal(err)
	}
	if pages := decode[[]page](t, raw); len(pages) != 1 || pages[0].Slug != "quarterly-numbers" {
		t.Fatalf("pages of c1: %+v", pages)
	}
	raw, err = h.PagesOf(ctx, "c9")
	if err != nil || string(raw) == "null" {
		t.Fatalf("pages of c9: %s %v", raw, err)
	}
	if pages := decode[[]page](t, raw); len(pages) != 0 {
		t.Fatalf("pages of c9: %+v", pages)
	}
}
