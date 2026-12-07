package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"tailscale.com/client/tailscale/apitype"
	"tailscale.com/ipn"
	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tailcfg"
	"tailscale.com/tsnet"
)

// authEnv are the variables tsnet would register a node from. A node must
// belong to the person who logs it in, never to an inherited credential.
var authEnv = []string{"TS_AUTHKEY", "TS_AUTH_KEY", "TS_CLIENT_SECRET", "TS_CLIENT_ID", "TS_ID_TOKEN", "TS_AUDIENCE"}

func newTailnetServer(dir string) (*tsnet.Server, error) {
	for _, k := range authEnv {
		os.Unsetenv(k)
	}
	name, err := nodeName()
	if err != nil {
		return nil, err
	}
	return &tsnet.Server{Dir: dir, Hostname: name, Logf: func(string, ...any) {}, UserLogf: log.Printf}, nil
}

func serve(ctx context.Context, dir, backend string) error {
	ts, err := newTailnetServer(dir)
	if err != nil {
		return err
	}
	defer ts.Close()
	lc, err := ts.LocalClient()
	if err != nil {
		return err
	}
	allowFile, err := allowPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(statusPath()), 0o700); err != nil {
		return err
	}
	defer os.Remove(statusPath())

	var owner atomic.Int64 // tailcfg.UserID of the node's owner
	allow := &allowList{path: allowFile}
	proxy := newProxy(backend)
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fromThisHost(r.RemoteAddr) {
			log.Printf("denied %s: this host's own tailnet node", r.RemoteAddr)
			http.Error(w, "forbidden: use a device of your own, not the host Shelley runs on", http.StatusForbidden)
			return
		}
		who, err := lc.WhoIs(r.Context(), r.RemoteAddr)
		if err != nil || !authorized(who, tailcfg.UserID(owner.Load()), allow.has) {
			if err == nil && who.UserProfile != nil {
				log.Printf("denied %s", who.UserProfile.LoginName)
			} else {
				log.Printf("denied %s: %v", r.RemoteAddr, err)
			}
			http.Error(w, "forbidden: this Shelley belongs to someone else", http.StatusForbidden)
			return
		}
		proxy.ServeHTTP(w, r)
	})

	errc := make(chan error, 1)
	var listening bool
	var last status
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		ipnSt, err := lc.StatusWithoutPeers(ctx)
		if err != nil {
			return err
		}
		if ipnSt.BackendState == ipn.NeedsLogin.String() && ipnSt.AuthURL == "" {
			// A running node whose key expired: ask for a new login URL.
			if err := lc.StartLoginInteractive(ctx); err != nil {
				return err
			}
		}
		st := publicStatus(ipnSt)
		if ipnSt.Self != nil {
			owner.Store(int64(ipnSt.Self.UserID))
		}
		if st.State == ipn.Running.String() && !listening {
			ln, err := ts.ListenTLS("tcp", ":443")
			if err != nil {
				return err
			}
			// Get the certificate now, so the URL works as soon as it is
			// published rather than after the first request's ACME exchange.
			if _, _, err := lc.CertPair(ctx, ts.CertDomains()[0]); err != nil {
				return fmt.Errorf("getting the HTTPS certificate: %w", err)
			}
			listening = true
			go func() { errc <- http.Serve(ln, handler) }()
		}
		if st != last {
			if err := writeStatus(st); err != nil {
				return err
			}
			log.Print(st)
			last = st
		}
		select {
		case <-ctx.Done():
			return nil
		case err := <-errc:
			return err
		case <-tick.C:
		}
	}
}

func publicStatus(s *ipnstate.Status) status {
	st := status{State: s.BackendState}
	if s.BackendState != ipn.Running.String() {
		st.LoginURL = s.AuthURL
		return st
	}
	if s.Self != nil {
		st.URL = "https://" + strings.TrimSuffix(s.Self.DNSName, ".") + "/"
		st.Owner = s.User[s.Self.UserID].LoginName
		if s.Self.KeyExpiry != nil {
			st.KeyExpiry = *s.Self.KeyExpiry
		}
	}
	return st
}

func writeStatus(st status) error {
	b, err := json.Marshal(st)
	if err != nil {
		return err
	}
	tmp := statusPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, statusPath())
}

// authorized reports whether the tailnet peer may use this Shelley: the
// node's owner, or a user the owner listed. Tagged nodes have no user.
func authorized(who *apitype.WhoIsResponse, owner tailcfg.UserID, allowed func(login string) bool) bool {
	if who == nil || who.Node == nil || who.UserProfile == nil || who.Node.IsTagged() || owner == 0 {
		return false
	}
	return who.UserProfile.ID == owner || allowed(who.UserProfile.LoginName)
}

// fromThisHost reports whether a connection comes from the tailnet node of
// the machine we run on (its system tailscaled). Every local user can
// originate traffic from that node, so its tailnet identity says nothing
// about who is asking; if it happens to be the owner's, admitting it would
// open this Shelley to all of them.
func fromThisHost(remoteAddr string) bool {
	ap, err := netip.ParseAddrPort(remoteAddr)
	if err != nil {
		return true
	}
	addrs, err := net.InterfaceAddrs()
	if err != nil {
		return true
	}
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if ip, ok := netip.AddrFromSlice(ipn.IP); ok && ip.Unmap() == ap.Addr().Unmap() {
				return true
			}
		}
	}
	return false
}

// allowList is the owner's file of tailnet logins to share with, one per
// line. It is re-read when it changes.
type allowList struct {
	path string

	mu     sync.Mutex
	mtime  time.Time
	logins map[string]bool
}

func (a *allowList) has(login string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	fi, err := os.Stat(a.path)
	if err != nil {
		a.logins, a.mtime = nil, time.Time{}
		return false
	}
	if !fi.ModTime().Equal(a.mtime) {
		f, err := os.Open(a.path)
		if err != nil {
			return false
		}
		defer f.Close()
		a.logins = map[string]bool{}
		for sc := bufio.NewScanner(f); sc.Scan(); {
			if l := strings.TrimSpace(sc.Text()); l != "" && !strings.HasPrefix(l, "#") {
				a.logins[strings.ToLower(l)] = true
			}
		}
		a.mtime = fi.ModTime()
	}
	return a.logins[strings.ToLower(login)]
}

// dialOwnSocket connects to the backend only if the socket belongs to this
// user, so the proxy can never be pointed at someone else's server.
func dialOwnSocket(ctx context.Context, path string) (net.Conn, error) {
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if st, ok := fi.Sys().(*syscall.Stat_t); !ok || fi.Mode()&os.ModeSocket == 0 || int(st.Uid) != os.Getuid() {
		return nil, fmt.Errorf("%s is not a socket owned by uid %d", path, os.Getuid())
	}
	return (&net.Dialer{}).DialContext(ctx, "unix", path)
}

// newProxy forwards to Shelley on its Unix socket. Shelley sees the Host
// the browser used (its WebSocket origin check needs it) and X-Forwarded-*
// headers set here, not by the client.
func newProxy(backend string) http.Handler {
	target := &url.URL{Scheme: "http", Host: "shelley"}
	return &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) {
			r.SetURL(target)
			r.Out.Host = r.In.Host
			r.SetXForwarded()
			r.Out.Header.Set("X-Forwarded-Proto", "https")
		},
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialOwnSocket(ctx, backend)
		}},
		FlushInterval: -1,
	}
}

func tailnetLogout(dir string) error {
	ts, err := newTailnetServer(dir)
	if err != nil {
		return err
	}
	ts.UserLogf = func(string, ...any) {}
	defer ts.Close()
	lc, err := ts.LocalClient()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return lc.Logout(ctx)
}

// dnsLabel reduces s to a valid DNS label.
func dnsLabel(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 63 {
		out = strings.Trim(out[:63], "-")
	}
	return out
}
