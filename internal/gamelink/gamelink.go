// Package gamelink builds the web page a status's game card links to.
package gamelink

import (
	"net/url"
	"path"
	"slices"

	appdb "github.com/jphastings/game-status/internal/db"
)

const Default = "cartridge"

// Destination is a site a game card can link to. page returns "" when the
// game lacks the id that site needs.
type Destination struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	page  func(appdb.CachedGame) string
}

func pathOf(base, suffix string, id func(appdb.CachedGame) string) func(appdb.CachedGame) string {
	return func(g appdb.CachedGame) string {
		if v := id(g); v == "" || v == "." || v == ".." {
			return ""
		}
		return base + url.PathEscape(id(g)) + suffix
	}
}

func slug(g appdb.CachedGame) string  { return g.Slug }
func igdb(g appdb.CachedGame) string  { return g.IGDBID }
func steam(g appdb.CachedGame) string { return g.SteamID }

// path.Base("") is ".", which pathOf rejects.
func rkey(g appdb.CachedGame) string { return path.Base(g.URI) }

// Destinations are in display order; the first is the default.
var Destinations = []Destination{
	{"cartridge", "Cartridge", pathOf("https://cartridge.dev/game/", "", slug)},
	// Postgame is keyed by IGDB id; Steam ids collide (postgame.at/games/620
	// is a different game).
	{"postgame", "Postgame", pathOf("https://postgame.at/games/", "", igdb)},
	{"popfeed", "Popfeed", pathOf("https://popfeed.social/video_game/", "", slug)},
	{"atmosphere", "ATmosphere Games", pathOf("https://atmosphere.games/sync/", "", rkey)},
	{"backloggd", "Backloggd", pathOf("https://backloggd.com/games/", "/", slug)},
	{"steam", "Steam store", pathOf("https://store.steampowered.com/app/", "", steam)},
}

func Valid(id string) bool {
	return slices.ContainsFunc(Destinations, func(d Destination) bool { return d.ID == id })
}

// URL is the page for g on the given destination. If the id is unknown or g
// lacks what that destination needs, Cartridge's page, then the Steam store
// page, are the fallbacks.
func URL(id string, g appdb.CachedGame) string {
	for _, d := range Destinations {
		if d.ID == id {
			if u := d.page(g); u != "" {
				return u
			}
		}
	}
	if u := Destinations[0].page(g); u != "" {
		return u
	}
	return Destinations[len(Destinations)-1].page(g)
}
