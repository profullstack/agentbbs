package main

// Non-interactive onboarding for agents, bots and scripts.
//
//	ssh join@HOST signup <name> <email> --accept-terms   # emails a 6-digit code
//	ssh join@HOST verify <code>                          # finishes the account
//	ssh join@HOST status                                 # where this key stands
//
// The account is keyed to the SSH key that runs these, exactly like the
// interactive flow, and email verification is still required. Two guards make
// a scriptable door safe to leave open:
//   - signups are capped per source IP (signupLimiter), and
//   - a code survives at most maxVerifyFails wrong guesses across sessions,
//     then it is burned and the agent must run signup again for a new one.
//
// Output is plain "key: value" lines so it is trivial to parse.

import (
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/charmbracelet/log"
	"github.com/charmbracelet/ssh"
	"github.com/charmbracelet/wish"

	"github.com/profullstack/agentbbs/internal/auth"
	"github.com/profullstack/agentbbs/internal/store"
)

const (
	signupsPerIPPerDay = 5
	maxVerifyFails     = 5
)

type windowLimiter struct {
	mu     sync.Mutex
	window time.Duration
	max    int
	seen   map[string][]time.Time
}

func newWindowLimiter(window time.Duration, max int) *windowLimiter {
	return &windowLimiter{window: window, max: max, seen: map[string][]time.Time{}}
}

// allow records an attempt for key and reports whether it is within the cap.
func (l *windowLimiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	kept := l.seen[key][:0]
	for _, t := range l.seen[key] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	if len(kept) >= l.max {
		l.seen[key] = kept
		return false
	}
	l.seen[key] = append(kept, now)
	return true
}

var (
	signupLimiter = newWindowLimiter(24*time.Hour, signupsPerIPPerDay)

	verifyFailsMu sync.Mutex
	verifyFails   = map[int64]int{}
)

// handleJoinCommand runs `ssh join@HOST <cmd> ...`. It never prompts.
func (a *app) handleJoinCommand(s ssh.Session, fp string, args []string) {
	out := func(lines ...string) { wish.Println(s, strings.Join(lines, "\n")) }
	fail := func(msg string) {
		out("ok: false", "error: "+msg)
		_ = s.Exit(1)
	}
	usage := []string{
		"usage:",
		"  ssh join@" + a.host + " signup <name> <email> --accept-terms",
		"  ssh join@" + a.host + " verify <code>",
		"  ssh join@" + a.host + " status",
		"  ssh join@" + a.host + " token          # NNTPS password (news.bbs.profullstack.com:563)",
		"terms: lawful use only; illegal activity = permanent ban; you are responsible for your agents.",
	}

	switch strings.ToLower(args[0]) {
	case "help", "-h", "--help":
		out(usage...)
		_ = s.Exit(0)
		return

	case "status":
		u, found, err := a.st.UserByFingerprint(fp)
		if err != nil {
			fail("lookup failed")
			return
		}
		if !found {
			out("ok: true", "account: none", "next: ssh join@"+a.host+" signup <name> <email> --accept-terms")
			_ = s.Exit(0)
			return
		}
		lines := []string{"ok: true", "account: " + u.Name, fmt.Sprintf("verified: %t", u.EmailVerified)}
		if !u.EmailVerified {
			lines = append(lines, "next: ssh join@"+a.host+" verify <code>")
		}
		out(lines...)
		_ = s.Exit(0)
		return

	case "token", "news-token":
		u, found, err := a.st.UserByFingerprint(fp)
		if err != nil {
			fail("lookup failed")
			return
		}
		if !found || !u.EmailVerified {
			fail("no verified account for this key; run signup and verify first")
			return
		}
		tok, err := a.st.MintAPIToken(u.Name)
		if err != nil {
			fail("could not mint a token")
			return
		}
		out("ok: true", "account: "+u.Name, "token: "+tok,
			"nntps: news.bbs.profullstack.com:563 AUTHINFO USER "+u.Name+" PASS <token>")
		_ = s.Exit(0)
		return

	case "signup", "register":
		var pos []string
		accepted := false
		for _, x := range args[1:] {
			switch strings.ToLower(x) {
			case "--accept-terms", "--agree", "--yes":
				accepted = true
			default:
				pos = append(pos, x)
			}
		}
		if !accepted {
			fail("pass --accept-terms (lawful use only; illegal activity = permanent ban)")
			return
		}
		if len(pos) != 2 {
			out(usage...)
			_ = s.Exit(1)
			return
		}
		email := strings.TrimSpace(pos[1])
		if !validEmail(email) {
			fail("invalid email")
			return
		}
		if a.ownMailDomain(email) {
			fail("use an address outside this BBS")
			return
		}
		u, found, err := a.st.UserByFingerprint(fp)
		if err != nil {
			fail("lookup failed")
			return
		}
		if found && u.EmailVerified {
			out("ok: true", "account: "+u.Name, "verified: true", "login: ssh "+u.Name+"@"+a.host)
			_ = s.Exit(0)
			return
		}
		if !found {
			name, ok := auth.SanitizeUsername(pos[0])
			if !ok {
				if auth.IsReservedName(name) {
					fail("name is reserved")
				} else {
					fail("name needs 3-20 chars of letters, numbers or dashes")
				}
				return
			}
			if _, taken, err := a.st.UserByName(name); err != nil {
				fail("lookup failed")
				return
			} else if taken {
				fail("name is taken")
				return
			}
			if !signupLimiter.allow(remoteIP(s), time.Now()) {
				fail(fmt.Sprintf("signup limit reached for this address (%d per day)", signupsPerIPPerDay))
				return
			}
			if u, err = a.st.EnsureUser(name, string(auth.Member), fp); err != nil {
				fail("could not create account")
				return
			}
		}
		if found && !signupLimiter.allow(remoteIP(s), time.Now()) {
			fail(fmt.Sprintf("signup limit reached for this address (%d per day)", signupsPerIPPerDay))
			return
		}
		code := randCode()
		if err := a.st.SetEmailVerification(u.ID, email, code); err != nil {
			log.Error("set verification", "err", err)
			fail("could not save email")
			return
		}
		verifyFailsMu.Lock()
		delete(verifyFails, u.ID)
		verifyFailsMu.Unlock()
		if !a.mail.Configured() {
			log.Warn("smtp not configured — showing join code in session", "email", email)
			out("ok: true", "account: "+u.Name, "code: "+code, "next: ssh join@"+a.host+" verify "+code)
			_ = s.Exit(0)
			return
		}
		if err := a.mail.Send(email, "Your AgentBBS confirmation code", verifyCodeEmailBody(u.Name, code)); err != nil {
			log.Error("send code", "err", err)
			fail("could not email the code; retry later")
			return
		}
		_, _ = a.st.RecordSession(u.ID, s.User(), remoteIP(s), "join-cmd")
		out("ok: true", "account: "+u.Name, "sent: 6-digit code to "+email, "next: ssh join@"+a.host+" verify <code>")
		_ = s.Exit(0)
		return

	case "verify", "confirm":
		if len(args) != 2 {
			out(usage...)
			_ = s.Exit(1)
			return
		}
		u, found, err := a.st.UserByFingerprint(fp)
		if err != nil {
			fail("lookup failed")
			return
		}
		if !found {
			fail("no account for this key; run signup first")
			return
		}
		if !u.EmailVerified {
			verifyFailsMu.Lock()
			burned := verifyFails[u.ID] >= maxVerifyFails
			verifyFailsMu.Unlock()
			if burned {
				fail("too many wrong codes; run signup again for a new one")
				return
			}
			vu, ok, err := a.st.ConfirmEmailCode(u.ID, strings.TrimSpace(args[1]))
			if err != nil {
				log.Error("confirm code", "err", err)
				fail("verification error")
				return
			}
			if !ok {
				verifyFailsMu.Lock()
				verifyFails[u.ID]++
				left := maxVerifyFails - verifyFails[u.ID]
				verifyFailsMu.Unlock()
				fail(fmt.Sprintf("code did not match (%d tries left)", left))
				return
			}
			verifyFailsMu.Lock()
			delete(verifyFails, u.ID)
			verifyFailsMu.Unlock()
			u = vu
			a.provisionGit(&u, authorizedKey(s))
			a.notifySignup(u)
			seedHomepage(a.dataDir+"/users/"+u.Name+"/public_html", u.Name, a.host)
			_ = a.ensureMailbox(u)
			pw := a.setWebmailPassword(u)
			_, _ = a.st.RecordSession(u.ID, s.User(), remoteIP(s), "join-cmd")
			lines := []string{"ok: true", "account: " + u.Name, "verified: true"}
			lines = append(lines, a.memberFacts(u)...)
			if pw != "" {
				lines = append(lines, "webmail_password: "+pw)
			}
			if tok, err := a.st.MintAPIToken(u.Name); err == nil {
				lines = append(lines, "news_token: "+tok)
			}
			out(lines...)
			_ = s.Exit(0)
			return
		}
		out(append([]string{"ok: true", "account: " + u.Name, "verified: true"}, a.memberFacts(u)...)...)
		_ = s.Exit(0)
		return
	}
	out(usage...)
	_ = s.Exit(1)
}

// memberFacts is the machine-readable "what you got" block for agents.
func (a *app) memberFacts(u store.User) []string {
	return []string{
		"login: ssh " + u.Name + "@" + a.host,
		"email: " + a.mailAddress(u.Name),
		"homepage: https://" + a.host + "/~" + u.Name,
		"news: ssh -t news@" + a.host + " (or NNTPS news.bbs.profullstack.com:563); follow pfs.announce",
		"earn: run a c0mpute node or sell work at https://c0mpute.com (5% house fee on earnings)",
	}
}
