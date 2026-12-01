package main

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/tailcfg"
)

func who(id tailcfg.UserID, login string, tags ...string) *apitype.WhoIsResponse {
	return &apitype.WhoIsResponse{
		Node:        &tailcfg.Node{Tags: tags},
		UserProfile: &tailcfg.UserProfile{ID: id, LoginName: login},
	}
}

func TestAuthorized(t *testing.T) {
	const owner = tailcfg.UserID(7)
	allowed := func(login string) bool { return login == "bob@example.com" }
	for _, tc := range []struct {
		name  string
		who   *apitype.WhoIsResponse
		owner tailcfg.UserID
		want  bool
	}{
		{"owner", who(7, "alice@example.com"), owner, true},
		{"stranger", who(8, "eve@example.com"), owner, false},
		{"shared", who(9, "bob@example.com"), owner, true},
		{"tagged node of owner", who(7, "alice@example.com", "tag:ci"), owner, false},
		{"owner not known yet", who(0, ""), 0, false},
		{"no identity", nil, owner, false},
	} {
		if got := authorized(tc.who, tc.owner, allowed); got != tc.want {
			t.Errorf("%s: authorized = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestFromThisHost(t *testing.T) {
	for addr, want := range map[string]bool{
		"127.0.0.1:1234":       true,  // an address of this machine
		"100.64.0.1:1234":      false, // some other tailnet node
		"[fd7a::1]:1234":       false,
		"not an address":       true, // fail closed
		"100.64.0.1":           true,
		"[::ffff:127.0.0.1]:1": true,
	} {
		if got := fromThisHost(addr); got != want {
			t.Errorf("fromThisHost(%q) = %v, want %v", addr, got, want)
		}
	}
}

func TestAllowListFollowsFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "tailnet-allow")
	a := &allowList{path: path}
	if a.has("bob@example.com") {
		t.Fatal("allowed with no file")
	}
	write := func(s string, mtime time.Time) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, mtime, mtime); err != nil {
			t.Fatal(err)
		}
	}
	t0 := time.Now()
	write("# friends\n Bob@Example.com \n\n", t0)
	if !a.has("bob@example.com") || a.has("eve@example.com") || a.has("# friends") {
		t.Fatal("wrong answers after first read")
	}
	write("carol@example.com\n", t0.Add(time.Second))
	if a.has("bob@example.com") || !a.has("carol@example.com") {
		t.Fatal("edit not picked up")
	}
	os.Remove(path)
	if a.has("carol@example.com") {
		t.Fatal("still allowed after the file was removed")
	}
}

// backend serves h on a Unix socket in a private directory, as Shelley does.
func backend(t *testing.T, h http.Handler) string {
	t.Helper()
	// Not t.TempDir(): its path can exceed the Unix socket path limit.
	dir, err := os.MkdirTemp("", "st")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	path := filepath.Join(dir, "web.sock")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h}
	go srv.Serve(ln)
	t.Cleanup(func() { srv.Close() })
	return path
}

func TestProxyHeaders(t *testing.T) {
	got := make(chan *http.Request, 1)
	sock := backend(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got <- r
		io.WriteString(w, "ok")
	}))
	front := httptest.NewServer(newProxy(sock))
	defer front.Close()

	req, _ := http.NewRequest("GET", front.URL+"/api/x?y=1", nil)
	req.Host = "shelley-alice-box.example.ts.net"
	req.Header.Set("X-Forwarded-For", "6.6.6.6")
	req.Header.Set("X-Forwarded-Host", "evil.example")
	req.Header.Set("X-Forwarded-Proto", "gopher")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if body, _ := io.ReadAll(res.Body); res.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("status %d body %q", res.StatusCode, body)
	}
	r := <-got
	if r.Host != req.Host {
		t.Errorf("Host = %q, want the browser's %q", r.Host, req.Host)
	}
	if r.URL.RequestURI() != "/api/x?y=1" {
		t.Errorf("URI = %q", r.URL.RequestURI())
	}
	if h := r.Header.Get("X-Forwarded-For"); h != "127.0.0.1" {
		t.Errorf("X-Forwarded-For = %q, want only the real peer", h)
	}
	if h := r.Header.Get("X-Forwarded-Host"); h != req.Host {
		t.Errorf("X-Forwarded-Host = %q", h)
	}
	if h := r.Header.Get("X-Forwarded-Proto"); h != "https" {
		t.Errorf("X-Forwarded-Proto = %q", h)
	}
}

func TestProxyBackendDown(t *testing.T) {
	front := httptest.NewServer(newProxy(filepath.Join(t.TempDir(), "absent.sock")))
	defer front.Close()
	res, err := http.Get(front.URL)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != http.StatusBadGateway {
		t.Fatalf("status = %d, want 502", res.StatusCode)
	}
}

func TestDialOwnSocketRefusesNonSockets(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plain")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := dialOwnSocket(context.Background(), file); err == nil {
		t.Fatal("dialed a regular file")
	}
	sock := backend(t, http.NotFoundHandler())
	link := filepath.Join(t.TempDir(), "link.sock")
	if err := os.Symlink(sock, link); err != nil {
		t.Fatal(err)
	}
	if _, err := dialOwnSocket(context.Background(), link); err == nil {
		t.Fatal("followed a symlink to a socket")
	}
	conn, err := dialOwnSocket(context.Background(), sock)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestDNSLabel(t *testing.T) {
	for in, want := range map[string]string{
		"shelley-alice-build1":      "shelley-alice-build1",
		"shelley-Al.Ice_x-host.lan": "shelley-al-ice-x-host-lan",
		"-shelley-":                 "shelley",
	} {
		if got := dnsLabel(in); got != want {
			t.Errorf("dnsLabel(%q) = %q, want %q", in, got, want)
		}
	}
	if got := dnsLabel("shelley-" + string(make([]byte, 80))); len(got) > 63 {
		t.Errorf("label of %d bytes", len(got))
	}
}
