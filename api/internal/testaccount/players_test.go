package testaccount

import (
	"regexp"
	"slices"
	"testing"
)

func TestPlayers(t *testing.T) {
	ok := regexp.MustCompile(`^[a-z]+(-[a-z]+)+$`)
	seen := map[string]bool{}
	for _, p := range players {
		u := playerUsername(p)
		if !ok.MatchString(u) || len(u) > 28 || seen[u] {
			t.Errorf("%s has the username %q", p, u)
		}
		seen[u] = true
	}
	if got := playerUsername("Luka Dončić"); got != "luka-doncic" {
		t.Errorf("Luka Dončić has the username %q", got)
	}
}

func TestPickPlayer(t *testing.T) {
	var used []string
	for range players {
		p := pickPlayer(used)
		if slices.Contains(used, p) {
			t.Fatalf("%s was picked twice with %d players left", p, len(players)-len(used))
		}
		used = append(used, p)
	}
	if p := pickPlayer(used); !slices.Contains(players, p) {
		t.Errorf("picked %q once every player was used", p)
	}
}
