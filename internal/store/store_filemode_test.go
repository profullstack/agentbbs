package store

import (
	"os"
	"path/filepath"
	"testing"
)

// The database holds members' emails, DMs and login IPs, so no other account
// on the host may read it, including after a write creates the WAL file.
func TestOpenMakesDatabaseOwnerOnly(t *testing.T) {
	path := filepath.Join(t.TempDir(), "t.db")
	st, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer st.Close()
	if _, err := st.EnsureUser("alice", "member", "SHA256:a"); err != nil {
		t.Fatalf("write: %v", err)
	}
	for _, p := range []string{path, path + "-wal", path + "-shm"} {
		fi, err := os.Stat(p)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			t.Fatalf("stat %s: %v", p, err)
		}
		if mode := fi.Mode().Perm(); mode&0o077 != 0 {
			t.Errorf("%s is %o, want no group/other access", filepath.Base(p), mode)
		}
	}
}
