package share

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const cliUsage = `usage: shelley share <command>

Publish pages (HTML or Markdown) for the other users of this machine and
their Shelleys, and work with the comments people leave on them.
PAGE is a slug of yours, @owner/slug, or the page's address.

  publish FILE|DIR [-slug S] [-title T] [-description D] [-m MESSAGE]
          [-to PAGE] [-with USER[:edit],...] [-everyone] [-replace]
                              publish, or publish a new version
  working PAGE [-title T] TEXT   open or update a "working on it" page; "" clears it
  list                        pages of yours and pages shared with you
  read PAGE [-o DIR] [-version N]   print the page's source, or save its files
  versions PAGE
  restore PAGE N              publish version N again as the newest
  grant PAGE USER [view|edit] let a user of this machine (or a tailnet login) in
  revoke PAGE USER
  access PAGE restricted|everyone
  comments PAGE [-all]        threads, with the ids to reply to
  comment PAGE [-block ID] [-quote WORDS] TEXT
  reply PAGE ID TEXT
  resolve PAGE ID
  delete PAGE
  link                        tie your browser's tailnet login to this account
  whoami
`

// RunCLI implements `shelley share`. It exits the process on failure.
func RunCLI(args []string) {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Fprint(os.Stderr, cliUsage)
		os.Exit(2)
	}
	if err := runCLI(context.Background(), NewClient(), args[0], args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "shelley share:", err)
		os.Exit(1)
	}
}

// page turns what the user typed into the API path of an artifact.
func page(ref, me string) (string, error) {
	if u, err := url.Parse(ref); err == nil && u.Scheme != "" {
		ref = strings.TrimPrefix(u.Path, "/")
	}
	owner, slug, ok := strings.Cut(ref, "/")
	if !ok {
		owner, slug = me, ref
	}
	owner = strings.TrimPrefix(owner, "@")
	if owner == "" || slug == "" || strings.Contains(slug, "/") {
		return "", fmt.Errorf("%q is not a page: use a slug, @owner/slug or the page's address", ref)
	}
	return "/api/a/" + url.PathEscape(owner) + "/" + url.PathEscape(slug), nil
}

var (
	htmlTitle = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	mdTitle   = regexp.MustCompile(`(?m)^#\s+(.+)$`)
)

func titleOf(name string, data []byte) string {
	re := htmlTitle
	if filepath.Ext(name) == ".md" {
		re = mdTitle
	}
	if m := re.FindSubmatch(data); m != nil {
		return strings.TrimSpace(string(m[1]))
	}
	return ""
}

func runCLI(ctx context.Context, c *Client, cmd string, args []string) error {
	var me struct {
		Name    string `json:"name"`
		BaseURL string `json:"base_url"`
	}
	if err := c.Do(ctx, "GET", "/api/me", nil, &me); err != nil {
		return err
	}
	fl := flag.NewFlagSet("share "+cmd, flag.ExitOnError)
	// parse accepts flags before and after the positional arguments.
	parse := func() []string {
		var pos []string
		for {
			fl.Parse(args)
			if fl.NArg() == 0 {
				return pos
			}
			pos, args = append(pos, fl.Arg(0)), fl.Args()[1:]
		}
	}
	need := func(pos []string, n int, what string) error {
		if len(pos) != n {
			return fmt.Errorf("usage: shelley share %s %s", cmd, what)
		}
		return nil
	}
	printArtifact := func(a artifactJSON) {
		fmt.Printf("%s\n  @%s/%s · version %d · %s · you: %s\n", a.URL, a.Owner, a.Slug, a.Version, a.Access, a.Role)
	}

	switch cmd {
	case "whoami":
		fmt.Printf("@%s\nbrowsers: %s\n", me.Name, me.BaseURL)
		return nil

	case "link":
		var out struct{ URL string }
		if err := c.Do(ctx, "POST", "/api/link", nil, &out); err != nil {
			return err
		}
		fmt.Printf("Open this in your browser within 10 minutes. It ties the tailnet login\nyou are signed in with there to @%s on this machine:\n\n  %s\n", me.Name, out.URL)
		return nil

	case "list":
		var list []artifactJSON
		if err := c.Do(ctx, "GET", "/api/artifacts", nil, &list); err != nil {
			return err
		}
		for _, a := range list {
			fmt.Printf("@%s/%s\t%s\tv%d\t%s\tyou: %s\t%d open comments\n", a.Owner, a.Slug, a.Title, a.Version, a.Access, a.Role, a.Comments)
		}
		return nil

	case "publish":
		req := publishRequest{ConversationID: os.Getenv("SHELLEY_CONVERSATION_ID"), Files: map[string][]byte{}}
		fl.StringVar(&req.Slug, "slug", "", "short name in the address (default: from the file name)")
		fl.StringVar(&req.Title, "title", "", "title (default: the page's own)")
		fl.StringVar(&req.Description, "description", "", "one line on what this is")
		fl.StringVar(&req.Message, "m", "", "what changed in this version")
		fl.BoolVar(&req.Replace, "replace", false, "overwrite a version you have not read")
		to := fl.String("to", "", "an existing page to publish a new version of, e.g. @owner/slug")
		with := fl.String("with", "", "users to share with, comma separated; USER:edit lets them publish too")
		everyone := fl.Bool("everyone", false, "let everyone who can reach the service view it")
		pos := parse()
		if err := need(pos, 1, "FILE|DIR [flags]"); err != nil {
			return err
		}
		src := pos[0]
		info, err := os.Stat(src)
		if err != nil {
			return err
		}
		if info.IsDir() {
			err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
				if err != nil || d.IsDir() {
					if d != nil && d.IsDir() && strings.HasPrefix(d.Name(), ".") && p != src {
						return filepath.SkipDir
					}
					return err
				}
				rel, _ := filepath.Rel(src, p)
				req.Files[filepath.ToSlash(rel)], err = os.ReadFile(p)
				return err
			})
		} else {
			req.Files[filepath.Base(src)], err = os.ReadFile(src)
		}
		if err != nil {
			return err
		}
		first := entry(func() map[string]string {
			m := map[string]string{}
			for p := range req.Files {
				m[p] = ""
			}
			return m
		}())
		if first == "" {
			return fmt.Errorf("%s has no .html or .md file to open", src)
		}
		if *to != "" {
			path, err := page(*to, me.Name)
			if err != nil {
				return err
			}
			parts := strings.Split(path, "/")
			req.Owner, _ = url.PathUnescape(parts[3])
			req.Slug, _ = url.PathUnescape(parts[4])
		}
		abs, err := filepath.Abs(src)
		if err != nil {
			return err
		}
		if req.Slug == "" {
			req.Slug = slugify(strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs)))
		}
		if req.Title == "" {
			req.Title = titleOf(first, req.Files[first])
		}
		var a artifactJSON
		if err := c.Do(ctx, "POST", "/api/artifacts", req, &a); err != nil {
			return err
		}
		path, _ := page("@"+a.Owner+"/"+a.Slug, me.Name)
		for _, w := range strings.FieldsFunc(*with, func(r rune) bool { return r == ',' }) {
			who, role, ok := strings.Cut(w, ":")
			if !ok {
				role = "view"
			}
			if err := c.Do(ctx, "PUT", path+"/grants", map[string]string{"principal": who, "role": role}, nil); err != nil {
				return err
			}
		}
		if *everyone {
			if err := c.Do(ctx, "PATCH", path, map[string]string{"access": "everyone"}, &a); err != nil {
				return err
			}
		}
		fmt.Printf("Published version %d of “%s”\n", a.Version, a.Title)
		printArtifact(a)
		if a.Access == "restricted" && *with == "" && a.Version == 1 {
			fmt.Println("Only you can open it. Share with: shelley share grant " + a.Slug + " USER")
		}
		return nil

	case "working":
		title := fl.String("title", "", "title, when this opens a new page")
		pos := parse()
		if err := need(pos, 2, "PAGE TEXT"); err != nil {
			return err
		}
		path, err := page(pos[0], me.Name)
		if err != nil {
			return err
		}
		var a artifactJSON
		err = c.Do(ctx, "GET", path, nil, &a)
		var ae *Error
		if errors.As(err, &ae) && ae.Code == "not_found" && !strings.Contains(pos[0], "/") {
			err = c.Do(ctx, "POST", "/api/artifacts", publishRequest{
				Slug: pos[0], Title: *title, ConversationID: os.Getenv("SHELLEY_CONVERSATION_ID"),
			}, &a)
		}
		if err != nil {
			return err
		}
		var out struct{ Viewers int }
		if err := c.Do(ctx, "POST", path+"/status", map[string]string{"text": pos[1]}, &out); err != nil {
			return err
		}
		fmt.Printf("%s\n  %d tab(s) watching\n", a.URL, out.Viewers)
		return nil

	case "read":
		out := fl.String("o", "", "directory to save all the files into")
		version := fl.String("version", "latest", "version number")
		pos := parse()
		if err := need(pos, 1, "PAGE [-o DIR] [-version N]"); err != nil {
			return err
		}
		path, err := page(pos[0], me.Name)
		if err != nil {
			return err
		}
		var versions []versionJSON
		if err := c.Do(ctx, "GET", path+"/versions", nil, &versions); err != nil {
			return err
		}
		if len(versions) == 0 {
			return errors.New("nothing is published there yet")
		}
		v := versions[0]
		if *version != "latest" {
			n, _ := strconv.ParseInt(*version, 10, 64)
			i := len(versions) - int(n)
			if n < 1 || i < 0 {
				return fmt.Errorf("no version %s; the latest is %d", *version, v.Number)
			}
			v = versions[i]
		}
		m := map[string]string{}
		for _, f := range v.Files {
			m[f] = ""
		}
		q := "?version=" + strconv.FormatInt(v.Number, 10)
		if *out == "" {
			data, err := c.Raw(ctx, "GET", path+"/files/"+entry(m)+q, nil)
			if err != nil {
				return err
			}
			_, err = os.Stdout.Write(data)
			return err
		}
		for _, f := range v.Files {
			data, err := c.Raw(ctx, "GET", path+"/files/"+f+q, nil)
			if err != nil {
				return err
			}
			dst := filepath.Join(*out, filepath.FromSlash(f))
			if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(dst, data, 0o644); err != nil {
				return err
			}
			fmt.Println(dst)
		}
		fmt.Fprintf(os.Stderr, "version %d by @%s\n", v.Number, v.Author)
		return nil

	case "versions":
		pos := parse()
		if err := need(pos, 1, "PAGE"); err != nil {
			return err
		}
		path, err := page(pos[0], me.Name)
		if err != nil {
			return err
		}
		var versions []versionJSON
		if err := c.Do(ctx, "GET", path+"/versions", nil, &versions); err != nil {
			return err
		}
		for _, v := range versions {
			by := "@" + v.Author
			if v.Agent {
				by += " (Shelley)"
			}
			fmt.Printf("v%d\t%s\t%s\t%s\n", v.Number, v.CreatedAt.Local().Format(time.DateTime), by, v.Message)
		}
		return nil

	case "restore":
		pos := parse()
		if err := need(pos, 2, "PAGE N"); err != nil {
			return err
		}
		path, err := page(pos[0], me.Name)
		if err != nil {
			return err
		}
		n, _ := strconv.ParseInt(strings.TrimPrefix(pos[1], "v"), 10, 64)
		var out struct{ Version int64 }
		if err := c.Do(ctx, "POST", path+"/restore", map[string]int64{"version": n}, &out); err != nil {
			return err
		}
		fmt.Printf("Version %d is now the newest, as version %d.\n", n, out.Version)
		return nil

	case "grant", "revoke", "access", "delete", "resolve":
		pos := parse()
		if len(pos) == 0 {
			return fmt.Errorf("usage: shelley share %s PAGE ...", cmd)
		}
		path, err := page(pos[0], me.Name)
		if err != nil {
			return err
		}
		var a artifactJSON
		switch {
		case cmd == "grant" && (len(pos) == 2 || len(pos) == 3):
			role := "view"
			if len(pos) == 3 {
				role = pos[2]
			}
			if err := c.Do(ctx, "PUT", path+"/grants", map[string]string{"principal": pos[1], "role": role}, &a); err != nil {
				return err
			}
			fmt.Printf("%s can now %s it: %s\n", pos[1], role, a.URL)
		case cmd == "revoke" && len(pos) == 2:
			if err := c.Do(ctx, "DELETE", path+"/grants/"+url.PathEscape(strings.TrimPrefix(pos[1], "@")), nil, nil); err != nil {
				return err
			}
			fmt.Printf("%s can no longer open it.\n", pos[1])
		case cmd == "access" && len(pos) == 2:
			if err := c.Do(ctx, "PATCH", path, map[string]string{"access": pos[1]}, &a); err != nil {
				return err
			}
			printArtifact(a)
		case cmd == "delete" && len(pos) == 1:
			if err := c.Do(ctx, "DELETE", path, nil, nil); err != nil {
				return err
			}
			fmt.Println("Deleted.")
		case cmd == "resolve" && len(pos) == 2:
			if err := c.Do(ctx, "PATCH", path+"/comments/"+pos[1], map[string]bool{"resolved": true}, nil); err != nil {
				return err
			}
			fmt.Println("Resolved.")
		default:
			fmt.Fprint(os.Stderr, cliUsage)
			os.Exit(2)
		}
		return nil

	case "comments":
		all := fl.Bool("all", false, "include resolved threads")
		asJSON := fl.Bool("json", false, "print JSON")
		pos := parse()
		if err := need(pos, 1, "PAGE [-all]"); err != nil {
			return err
		}
		path, err := page(pos[0], me.Name)
		if err != nil {
			return err
		}
		var threads []commentJSON
		if err := c.Do(ctx, "GET", path+"/comments", nil, &threads); err != nil {
			return err
		}
		if *asJSON {
			return json.NewEncoder(os.Stdout).Encode(threads)
		}
		line := func(indent string, c commentJSON) {
			who := "@" + c.Author
			if c.Agent {
				who += " (Shelley)"
			}
			fmt.Printf("%s#%d %s, %s: %s\n", indent, c.ID, who, c.CreatedAt.Local().Format(time.DateTime), c.Body)
			for _, r := range c.Reactions {
				fmt.Printf("%s   %s %s\n", indent, r.Emoji, strings.Join(r.By, ", "))
			}
		}
		shown := 0
		for _, t := range threads {
			if t.Resolved && !*all {
				continue
			}
			shown++
			switch {
			case t.Quote != "":
				fmt.Printf("on “%s” (block %s, version %d)", t.Quote, t.Block, t.Version)
			case t.Block != "":
				fmt.Printf("on block %s: “%s” (version %d)", t.Block, t.BlockText, t.Version)
			default:
				fmt.Print("on the whole page")
			}
			if t.Resolved {
				fmt.Print(" [resolved]")
			}
			fmt.Println()
			line("  ", t)
			for _, r := range t.Replies {
				line("    ", r)
			}
			fmt.Println()
		}
		if shown == 0 {
			fmt.Println("No open comments.")
		}
		return nil

	case "comment", "reply":
		block := fl.String("block", "", "block id to pin the comment to")
		quote := fl.String("quote", "", "words inside that block to highlight")
		pos := parse()
		body := map[string]any{"block": *block, "quote": *quote}
		if cmd == "reply" {
			if err := need(pos, 3, "PAGE ID TEXT"); err != nil {
				return err
			}
			id, err := strconv.ParseInt(strings.TrimPrefix(pos[1], "#"), 10, 64)
			if err != nil {
				return fmt.Errorf("bad comment id %q", pos[1])
			}
			body["parent_id"], body["body"] = id, pos[2]
		} else {
			if err := need(pos, 2, "PAGE [-block ID] [-quote WORDS] TEXT"); err != nil {
				return err
			}
			body["body"] = pos[1]
		}
		path, err := page(pos[0], me.Name)
		if err != nil {
			return err
		}
		var out commentJSON
		if err := c.Do(ctx, "POST", path+"/comments", body, &out); err != nil {
			return err
		}
		fmt.Printf("Posted as #%d.\n", out.ID)
		return nil
	}
	fmt.Fprint(os.Stderr, cliUsage)
	os.Exit(2)
	return nil
}
