package main

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/profullstack/agentbbs/internal/auth"
	"github.com/profullstack/agentbbs/internal/store"
)

// addKeyCmd lets one more SSH key sign in as an existing member, so an account
// is not tied to the single machine it first signed in from:
//
//	agentbbs add-key NAME 'ssh-ed25519 AAAA… comment'
//	agentbbs add-key NAME SHA256:…
//
// Without it, a member on a new machine gets the finger card (the key is "not
// theirs") and cannot reach the hub.
func addKeyCmd(st store.Store, args []string) {
	if len(args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: agentbbs add-key <username> <authorized_keys line | SHA256:fingerprint>")
		os.Exit(2)
	}
	name := strings.ToLower(args[0])
	key := strings.TrimSpace(strings.Join(args[1:], " "))
	fp := key
	if !strings.HasPrefix(key, "SHA256:") {
		var err error
		if fp, err = auth.FingerprintAuthorizedKey(key); err != nil {
			fmt.Fprintln(os.Stderr, "parse key:", err)
			os.Exit(2)
		}
	}
	u, found, err := st.UserByName(name)
	if err != nil || !found {
		fmt.Fprintln(os.Stderr, "no such user:", name)
		os.Exit(1)
	}
	if err := st.AddUserKey(u.ID, fp); err != nil {
		if errors.Is(err, store.ErrKeyInUse) {
			fmt.Fprintln(os.Stderr, "that key already signs in as another account")
		} else {
			fmt.Fprintln(os.Stderr, "add key:", err)
		}
		os.Exit(1)
	}
	fmt.Printf("%s can now sign in with %s\n", u.Name, fp)
}
