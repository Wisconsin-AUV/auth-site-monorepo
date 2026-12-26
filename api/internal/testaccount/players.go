package testaccount

import (
	"math/rand/v2"
	"slices"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var players = []string{
	"Aaron Gordon", "Ace Bailey", "Alperen Şengün", "Amen Thompson", "Andrew Nembhard",
	"Anfernee Simons", "Anthony Edwards", "Austin Reaves", "Ausar Thompson", "Bam Adebayo",
	"Brandon Miller", "Cade Cunningham", "Cason Wallace", "Chet Holmgren", "Coby White",
	"Cooper Flagg", "Darius Garland", "Deni Avdija", "Derrick White", "Desmond Bane",
	"Devin Booker", "Domantas Sabonis", "Donovan Mitchell", "Dylan Harper", "Dyson Daniels",
	"Evan Mobley", "Franz Wagner", "Giannis Antetokounmpo", "Isaiah Hartenstein", "Ja Morant",
	"Jalen Brunson", "Jalen Duren", "Jalen Johnson", "Jalen Suggs", "Jalen Williams",
	"Jamal Murray", "Jarrett Allen", "Jaylen Brown", "Jayson Tatum", "Josh Giddey",
	"Josh Hart", "Karl-Anthony Towns", "Keyonte George", "Kon Knueppel", "LaMelo Ball",
	"Lauri Markkanen", "Luka Dončić", "Matas Buzelis", "Mikal Bridges", "Nikola Jokić",
	"Onyeka Okongwu", "Paolo Banchero", "Pascal Siakam", "Reed Sheppard", "Scottie Barnes",
	"Shaedon Sharpe", "Shai Gilgeous-Alexander", "Stephen Curry", "Stephon Castle", "Trae Young",
	"Tyler Herro", "Tyrese Haliburton", "Tyrese Maxey", "Victor Wembanyama", "Zach Edey",
}

// pickPlayer returns a random player who isn't in used, or any of them once
// they all are.
func pickPlayer(used []string) string {
	free := slices.DeleteFunc(slices.Clone(players), func(p string) bool { return slices.Contains(used, p) })
	if len(free) == 0 {
		free = players
	}
	return free[rand.IntN(len(free))] //nolint:gosec // nothing depends on this being hard to guess
}

// playerUsername turns "Luka Dončić" into "luka-doncic".
func playerUsername(name string) string {
	plain := strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return r
	}, norm.NFD.String(name))
	return strings.Join(strings.Fields(strings.ToLower(plain)), "-")
}
