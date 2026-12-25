package db

import (
	"context"
	"database/sql"
	"time"
)

// CachedGame's URI is the games.gamesgamesgamesgames.game record's own
// AT-URI (goes in the status record's `game` field). Its rkey, Slug, IGDBID and
// SteamID are what gamelink builds the embed's external.uri from. SteamID is
// the cache key, not a stored column.
type CachedGame struct {
	URI     string
	Slug    string
	IGDBID  string
	SteamID string
	Name    string
	Summary string
}

const gameCacheTTL = 24 * time.Hour

func GetCachedGame(ctx context.Context, conn *sql.DB, steamID string) (*CachedGame, error) {
	var g CachedGame
	var cachedAt string
	err := conn.QueryRowContext(ctx, `SELECT game_uri, slug, igdb_id, name, summary, cached_at FROM game_cache WHERE steam_id = ?`, steamID).
		Scan(&g.URI, &g.Slug, &g.IGDBID, &g.Name, &g.Summary, &cachedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	g.SteamID = steamID
	at, err := time.Parse(time.RFC3339, cachedAt)
	if err != nil {
		return nil, err
	}
	if time.Since(at) > gameCacheTTL {
		return nil, nil
	}
	return &g, nil
}

func SetCachedGame(ctx context.Context, conn *sql.DB, steamID string, g CachedGame) error {
	_, err := conn.ExecContext(ctx, `
		INSERT INTO game_cache (steam_id, game_uri, slug, igdb_id, name, summary, cached_at) VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(steam_id) DO UPDATE SET game_uri = excluded.game_uri, slug = excluded.slug, igdb_id = excluded.igdb_id, name = excluded.name, summary = excluded.summary, cached_at = excluded.cached_at
	`, steamID, g.URI, g.Slug, g.IGDBID, g.Name, g.Summary, time.Now().UTC().Format(time.RFC3339))
	return err
}
