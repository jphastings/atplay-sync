package gamelink

import (
	"slices"
	"testing"

	appdb "github.com/jphastings/game-status/internal/db"
)

func TestURL(t *testing.T) {
	portal := appdb.CachedGame{URI: "at://did:web:gamesgamesgamesgames.games/games.gamesgamesgamesgames.game/3mghbbtqe7n2d", Slug: "portal-2", IGDBID: "72", SteamID: "620"}
	cartridge := "https://cartridge.dev/game/portal-2"
	cases := []struct {
		id   string
		game appdb.CachedGame
		want string
	}{
		{"cartridge", portal, cartridge},
		{"postgame", portal, "https://postgame.at/games/72"},
		{"popfeed", portal, "https://popfeed.social/video_game/portal-2"},
		{"atmosphere", portal, "https://atmosphere.games/sync/3mghbbtqe7n2d"},
		{"backloggd", portal, "https://backloggd.com/games/portal-2/"},
		{"steam", portal, "https://store.steampowered.com/app/620"},
		{"postgame", appdb.CachedGame{Slug: "portal-2", SteamID: "620"}, cartridge}, // no IGDB id
		{"steam", appdb.CachedGame{Slug: "portal-2", IGDBID: "72"}, cartridge},      // no Steam id
		{"atmosphere", appdb.CachedGame{Slug: "portal-2"}, cartridge},               // no record URI
		{"", portal, cartridge},
		{"respawn", portal, cartridge},
		{"popfeed", appdb.CachedGame{SteamID: "620"}, "https://store.steampowered.com/app/620"},
		{"cartridge", appdb.CachedGame{SteamID: "620"}, "https://store.steampowered.com/app/620"},
		{"backloggd", appdb.CachedGame{Slug: "..", SteamID: "620"}, "https://store.steampowered.com/app/620"},
		{"cartridge", appdb.CachedGame{Slug: "a/b?c#d e"}, "https://cartridge.dev/game/a%2Fb%3Fc%23d%20e"},
	}
	for _, c := range cases {
		t.Run(c.id+"/"+c.want, func(t *testing.T) {
			if got := URL(c.id, c.game); got != c.want {
				t.Fatalf("URL(%q) = %q, want %q", c.id, got, c.want)
			}
		})
	}
}

func TestDestinations_OrderAndDefault(t *testing.T) {
	var ids []string
	for _, d := range Destinations {
		ids = append(ids, d.ID)
	}
	if want := []string{"cartridge", "postgame", "popfeed", "atmosphere", "backloggd", "steam"}; !slices.Equal(ids, want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
	if Destinations[0].ID != Default {
		t.Fatalf("first destination %q is not the default %q", Destinations[0].ID, Default)
	}
	if !Valid("postgame") || Valid("respawn") || Valid("") {
		t.Fatal("Valid: want postgame valid, respawn and empty invalid")
	}
}
