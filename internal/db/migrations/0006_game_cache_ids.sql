-- A 24h cache, so emptying it only costs one Cartridge lookup per game.
DROP TABLE game_cache;

CREATE TABLE game_cache (
  steam_id TEXT PRIMARY KEY,
  game_uri TEXT NOT NULL,
  slug TEXT NOT NULL,
  igdb_id TEXT NOT NULL,
  name TEXT NOT NULL,
  summary TEXT NOT NULL,
  cached_at TEXT NOT NULL
);
