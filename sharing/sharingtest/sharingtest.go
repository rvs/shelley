// Package sharingtest gives a test a host with a share service.
package sharingtest

import (
	"testing"

	"github.com/aifoundry-org/spacecat/spacecattest"
)

// Start runs a real share service for the test, as though the test's
// Shelley belonged to user, and points sharing.Local at it.
func Start(t *testing.T, user string) {
	t.Helper()
	t.Setenv("SPACECAT_SOCKET", spacecattest.Start(t, user).Socket)
}
