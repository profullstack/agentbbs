package main

import (
	"os"
	"strings"
	"testing"
)

// The web homepage at https://${DOMAIN}/ is written by setup.sh from a heredoc.
// It carries the pit.world "daily game by email" signup: a plain form posted to
// pit.world for the games.pit.world list. Pin it, and pin that no CSP
// form-action the deploy writes ever blocks it.
func readHomepage(t *testing.T) (setup, page string) {
	t.Helper()
	b, err := os.ReadFile("../../setup.sh")
	if err != nil {
		t.Fatal(err)
	}
	setup = string(b)
	start := strings.Index(setup, `cat > "$DATA_DIR/web/index.html" <<HTML`)
	if start < 0 {
		t.Fatal("homepage heredoc not found in setup.sh")
	}
	end := strings.Index(setup[start:], "\nHTML\n")
	if end < 0 {
		t.Fatal("homepage heredoc terminator not found")
	}
	return setup, setup[start : start+end]
}

func TestHomepageDailyGameSignup(t *testing.T) {
	_, page := readHomepage(t)
	for _, want := range []string{
		`<form action="https://pit.world/subscribe" method="post">`,
		`<input type="hidden" name="site" value="games.pit.world">`,
		`type="email" name="email"`,
		`maxlength="254" required`,
		`name="website" type="text" tabindex="-1" autocomplete="off" aria-hidden="true"`,
		`Send me the daily game`,
		`Get the daily game by email`,
		`<a href="https://pit.world/games">pit.world games</a>`,
	} {
		if !strings.Contains(page, want) {
			t.Errorf("homepage is missing %q", want)
		}
	}
}

func TestNoCSPBlocksPitWorldForm(t *testing.T) {
	setup, _ := readHomepage(t)
	for _, line := range strings.Split(setup, "\n") {
		if strings.Contains(line, "form-action") && !strings.Contains(line, "https://pit.world") {
			t.Errorf("CSP form-action must allow https://pit.world: %s", strings.TrimSpace(line))
		}
	}
}
