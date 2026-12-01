// Command shelley-tailnet puts one user's Shelley on their tailnet: a tsnet
// node, owned by whoever logs it in, serving HTTPS to that owner (and the
// logins in the allow file) and proxying to Shelley's Unix socket.
// See docs/tailnet.md.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"os/user"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch cmd, args := os.Args[1], os.Args[2:]; cmd {
	case "serve":
		fs := flag.NewFlagSet("serve", flag.ExitOnError)
		dir := fs.String("dir", "", "tsnet state directory (required)")
		backend := fs.String("backend", "", "Shelley's Unix socket (required)")
		fs.Parse(args)
		if *dir == "" || *backend == "" {
			usage()
		}
		ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
		defer stop()
		err = serve(ctx, *dir, *backend)
	case "enable":
		err = enable()
	case "status":
		err = printStatus()
	case "disable":
		err = systemctl("disable", "--now")
	case "logout":
		err = logout()
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "shelley-tailnet:", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage: shelley-tailnet enable | status | disable | logout
       shelley-tailnet serve -dir DIR -backend SOCKET   (run by systemd)`)
	os.Exit(2)
}

// status is what serve publishes for the other subcommands.
type status struct {
	State     string    `json:"state"` // an ipn.State: NeedsLogin, NeedsMachineAuth, Running, ...
	LoginURL  string    `json:"login_url,omitempty"`
	URL       string    `json:"url,omitempty"`
	Owner     string    `json:"owner,omitempty"`
	KeyExpiry time.Time `json:"key_expiry,omitzero"`
}

// runtimeDir is the user's systemd runtime directory. It is derived rather
// than read from the environment alone because sessions that skip PAM (some
// SSH servers) do not set XDG_RUNTIME_DIR.
func runtimeDir() string {
	if d := os.Getenv("XDG_RUNTIME_DIR"); d != "" {
		return d
	}
	return "/run/user/" + strconv.Itoa(os.Getuid())
}

func statusPath() string { return filepath.Join(runtimeDir(), "shelley-tailnet", "status.json") }

func stateDir() (string, error) {
	if d := os.Getenv("XDG_STATE_HOME"); d != "" {
		return filepath.Join(d, "shelley-tailnet"), nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, ".local", "state", "shelley-tailnet"), err
}

func allowPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "shelley", "tailnet-allow"), err
}

func readStatus() (status, error) {
	var st status
	b, err := os.ReadFile(statusPath())
	if errors.Is(err, os.ErrNotExist) {
		return st, errors.New("not running; start it with: shelley-tailnet enable")
	}
	if err != nil {
		return st, err
	}
	return st, json.Unmarshal(b, &st)
}

func (st status) String() string {
	switch {
	case st.State == "Running":
		s := fmt.Sprintf("Serving %s (owner %s)", st.URL, st.Owner)
		if !st.KeyExpiry.IsZero() {
			s += fmt.Sprintf("\nLogin expires %s", st.KeyExpiry.Local().Format("2006-01-02"))
		}
		return s
	case st.LoginURL != "":
		return "To authenticate, visit: " + st.LoginURL
	case st.State == "NeedsMachineAuth":
		return "Waiting for a tailnet admin to approve this device"
	}
	return "State: " + st.State
}

func printStatus() error {
	st, err := readStatus()
	if err != nil {
		return err
	}
	fmt.Println(st)
	if st.State != "Running" {
		os.Exit(1)
	}
	return nil
}

func run(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	cmd.Env = append(os.Environ(), "XDG_RUNTIME_DIR="+runtimeDir())
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("%s %v: %w", name, args, err)
	}
	return nil
}

func systemctl(args ...string) error {
	return run("systemctl", append(append([]string{"--user"}, args...), "shelley.service", "shelley-tailnet.service")...)
}

// enable makes both services run now and from boot on, without a login
// session, then walks the user through the tailnet login.
func enable() error {
	if err := run("loginctl", "enable-linger", strconv.Itoa(os.Getuid())); err != nil {
		return err
	}
	// Lingering starts the user's service manager; wait for its bus.
	deadline := time.Now().Add(30 * time.Second)
	for bus := filepath.Join(runtimeDir(), "bus"); ; time.Sleep(100 * time.Millisecond) {
		if _, err := os.Stat(bus); err == nil {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("no user service manager at %s", bus)
		}
	}
	if err := systemctl("enable", "--now"); err != nil {
		return err
	}
	var shown string
	seen := time.Now()
	for ; ; time.Sleep(500 * time.Millisecond) {
		st, err := readStatus()
		if err != nil { // serve has not published yet, or keeps failing
			if time.Since(seen) > 30*time.Second {
				return errors.New("the endpoint is not coming up; see: journalctl --user -u shelley-tailnet")
			}
			continue
		}
		seen = time.Now()
		if s := st.String(); s != shown && (st.State == "Running" || st.LoginURL != "" || st.State == "NeedsMachineAuth") {
			fmt.Println(s)
			shown = s
		}
		if st.State == "Running" {
			return nil
		}
	}
}

// logout removes this node's tailnet identity: it expires the node key at
// the control plane and deletes the local state.
func logout() error {
	if err := systemctl("disable", "--now"); err != nil {
		return err
	}
	dir, err := stateDir()
	if err != nil {
		return err
	}
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err := tailnetLogout(dir); err != nil {
		return err
	}
	return os.RemoveAll(dir)
}

// nodeName is the tailnet hostname for the current user's Shelley on this
// host: one node per (user, host).
func nodeName() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	host, err := os.Hostname()
	if err != nil {
		return "", err
	}
	return dnsLabel("shelley-" + u.Username + "-" + host), nil
}
