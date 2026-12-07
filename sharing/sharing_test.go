package sharing

import (
	"context"
	"encoding/json"
	"os/exec"
	"strings"
	"testing"

	"github.com/aifoundry-org/spacecat/client"
	"github.com/aifoundry-org/spacecat/spacecattest"
)

// host is ann's Shelley on a host with a share service, and ann herself.
func host(t *testing.T) (Host, *client.Client) {
	t.Helper()
	h, people := hostAnd(t)
	return h, people("ann")
}

func hostAnd(t *testing.T) (Host, func(name string) *client.Client) {
	t.Helper()
	svc := spacecattest.Start(t, "ann")
	t.Setenv("SPACECAT_SOCKET", svc.Socket)
	return Local(), func(name string) *client.Client { return client.Dial(svc.Person(name)) }
}

type page struct {
	Owner, Slug, Title, URL string
	Version                 int
	ConversationID          string `json:"conversation_id"`
	Status                  *struct{ Text string }
}

func decode[T any](t *testing.T, raw json.RawMessage) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("%v in %s", err, raw)
	}
	return v
}

// This package is the only one of Shelley's that knows spacecat, and all it
// builds in is spacecat's client, which is standard library only.
func TestTheBoundary(t *testing.T) {
	out, err := exec.Command("go", "list", "-f", `{{.ImportPath}}: {{join .Imports " "}} {{join .TestImports " "}} {{join .XTestImports " "}}`, "shelley.exe.dev/...").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		pkg, imports, _ := strings.Cut(line, ": ")
		if strings.Contains(imports, "aifoundry-org/spacecat") && !strings.HasPrefix(pkg, "shelley.exe.dev/sharing") {
			t.Errorf("%s imports spacecat; only shelley.exe.dev/sharing and its test helper may", pkg)
		}
	}
	out, err = exec.Command("go", "list", "-deps", "-f", `{{.ImportPath}}`, ".").Output()
	if err != nil {
		t.Fatal(err)
	}
	for _, dep := range strings.Fields(string(out)) {
		if strings.Contains(dep, "aifoundry-org/spacecat") && dep != "github.com/aifoundry-org/spacecat/client" {
			t.Errorf("Shelley would build in %s", dep)
		}
	}
}

func TestAvailable(t *testing.T) {
	t.Setenv("SPACECAT_SOCKET", t.TempDir()+"/none.sock")
	if Local().Available() {
		t.Fatal("available without a socket")
	}
	h, _ := host(t)
	if !h.Available() {
		t.Fatal("not available with a service running")
	}
	me, err := h.Me(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if me["name"] != "ann" || me["base_url"] != "https://share.test" {
		t.Fatalf("me: %v", me)
	}
}

// Sharing from the UI: publishing what is already published gives the page back.
func TestPublish(t *testing.T) {
	ctx := context.Background()
	h, _ := host(t)
	files := map[string]string{"index.html": "<!doctype html><title>T</title><p>one</p>"}
	raw, err := h.Publish(ctx, "Quarterly numbers", "c1", files)
	if err != nil {
		t.Fatal(err)
	}
	p := decode[page](t, raw)
	if p.Owner != "ann" || p.Slug != "quarterly-numbers" || p.Version != 1 || p.ConversationID != "c1" {
		t.Fatalf("published: %+v", p)
	}
	raw, err = h.Publish(ctx, "Quarterly numbers", "c1", files)
	if err != nil {
		t.Fatal(err)
	}
	if again := decode[page](t, raw); again.URL != p.URL || again.Version != 1 {
		t.Fatalf("publishing the same again: %+v", again)
	}
}
