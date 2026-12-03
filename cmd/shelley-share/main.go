// Command shelley-share is the host-wide share service: the Shelleys of
// this machine publish pages to it over a Unix socket, and people read and
// comment on them in a browser, over the tailnet. See docs/sharing.md.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"os/user"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/tailscale/peercred"
	"tailscale.com/ipn"
	"tailscale.com/tsnet"

	"shelley.exe.dev/share"
)

type devFlags []string

func (d *devFlags) String() string     { return strings.Join(*d, ",") }
func (d *devFlags) Set(v string) error { *d = append(*d, v); return nil }

func main() {
	dir := flag.String("dir", "", "state directory (required)")
	socket := flag.String("socket", share.DefaultSocket, "Unix socket the Shelleys of this host talk to")
	tailnet := flag.Bool("tailnet", false, "serve browsers on the tailnet, as node share-<host>")
	baseURL := flag.String("base-url", "", "address browsers use, when not on the tailnet")
	var dev devFlags
	flag.Var(&dev, "dev", "ADDR=USER: serve browsers on ADDR without TLS, every request acting as USER (testing only; repeatable)")
	flag.Parse()
	if *dir == "" {
		flag.Usage()
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *dir, *socket, *tailnet, *baseURL, dev); err != nil {
		log.Fatal("shelley-share: ", err)
	}
}

type peerKey struct{}

func run(ctx context.Context, dir, socket string, tailnet bool, baseURL string, dev []string) error {
	store, err := share.OpenStore(ctx, dir)
	if err != nil {
		return err
	}
	defer store.Close()
	var base atomic.Pointer[string]
	base.Store(&baseURL)
	srv := share.NewServer(store, func() string { return *base.Load() })
	errc := make(chan error, 4)

	// The agents' door. Who is calling is whoever owns the connecting
	// process, which the kernel tells us; nothing the caller sends is trusted.
	if err := os.Remove(socket); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	ln, err := net.Listen("unix", socket)
	if err != nil {
		return err
	}
	defer ln.Close()
	if err := os.Chmod(socket, 0o666); err != nil {
		return err
	}
	agents := &http.Server{
		Handler: srv.Handler(false, func(r *http.Request) (share.Viewer, error) {
			name, _ := r.Context().Value(peerKey{}).(string)
			if name == "" {
				return share.Viewer{}, errors.New("cannot tell which user is calling")
			}
			return share.Viewer{Name: name, Agent: true}, nil
		}),
		ConnContext: func(ctx context.Context, c net.Conn) context.Context {
			creds, err := peercred.Get(c)
			if err != nil {
				return ctx
			}
			uid, ok := creds.UserID()
			if !ok {
				return ctx
			}
			u, err := user.LookupId(uid)
			if err != nil {
				return ctx
			}
			return context.WithValue(ctx, peerKey{}, u.Username)
		},
	}
	go func() { errc <- agents.Serve(ln) }()
	log.Printf("agents: %s", socket)

	for _, d := range dev {
		addr, name, ok := strings.Cut(d, "=")
		if !ok {
			return fmt.Errorf("-dev wants ADDR=USER, got %q", d)
		}
		h := srv.Handler(true, func(*http.Request) (share.Viewer, error) { return share.Viewer{Name: name}, nil })
		go func() { errc <- http.ListenAndServe(addr, h) }()
		log.Printf("dev: http://%s as %s", addr, name)
	}

	if tailnet {
		go func() { errc <- serveTailnet(ctx, filepath.Join(dir, "tsnet"), srv, &base) }()
	}
	select {
	case <-ctx.Done():
		return nil
	case err := <-errc:
		return err
	}
}

// serveTailnet runs the browsers' door: a tsnet node, with every request
// attributed to the tailnet user the connection comes from.
func serveTailnet(ctx context.Context, dir string, srv *share.Server, base *atomic.Pointer[string]) error {
	// The node must be logged in by a person, once; an auth key in the
	// environment would join it to whatever tailnet the key is for.
	for _, k := range []string{"TS_AUTHKEY", "TS_AUTH_KEY", "TS_CLIENT_SECRET", "TS_CLIENT_ID", "TS_ID_TOKEN", "TS_AUDIENCE"} {
		os.Unsetenv(k)
	}
	host, err := os.Hostname()
	if err != nil {
		return err
	}
	host, _, _ = strings.Cut(host, ".")
	ts := &tsnet.Server{Dir: dir, Hostname: "share-" + host, Logf: func(string, ...any) {}, UserLogf: log.Printf}
	defer ts.Close()
	lc, err := ts.LocalClient()
	if err != nil {
		return err
	}
	handler := srv.Handler(true, func(r *http.Request) (share.Viewer, error) {
		who, err := lc.WhoIs(r.Context(), r.RemoteAddr)
		if err != nil {
			return share.Viewer{}, err
		}
		if who.Node == nil || who.UserProfile == nil || who.Node.IsTagged() {
			return share.Viewer{}, errors.New("only devices signed in as a person can open shared pages")
		}
		return srv.Resolve(r.Context(), who.UserProfile.LoginName)
	})
	errc := make(chan error, 1)
	var listening bool
	var lastURL string
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		st, err := lc.StatusWithoutPeers(ctx)
		if err != nil {
			return err
		}
		if st.BackendState == ipn.NeedsLogin.String() {
			if st.AuthURL == "" {
				if err := lc.StartLoginInteractive(ctx); err != nil {
					return err
				}
			} else if st.AuthURL != lastURL {
				lastURL = st.AuthURL
				log.Printf("to put the share service on your tailnet, open %s", st.AuthURL)
			}
		}
		if st.BackendState == ipn.Running.String() && !listening {
			ln, err := ts.ListenTLS("tcp", ":443")
			if err != nil {
				return err
			}
			domain := ts.CertDomains()[0]
			if _, _, err := lc.CertPair(ctx, domain); err != nil {
				return fmt.Errorf("getting the HTTPS certificate: %w", err)
			}
			u := "https://" + domain
			base.Store(&u)
			listening = true
			log.Printf("browsers: %s", u)
			go func() { errc <- http.Serve(ln, handler) }()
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
