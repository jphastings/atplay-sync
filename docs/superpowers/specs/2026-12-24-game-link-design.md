# Game link: choose where a status's game card points

## Why

A user asked to pick where clicking a game in their status goes (Cartridge,
Postgame, …). Today every status record's `embed.external.uri` is
`cartridge.dev/game/<slug>`; that's our choice, not the lexicon's — `uri` is
any URL. No lexicon changes; the `game` field still points at the Cartridge
catalogue record.

## Approaches

- **Fixed list of destinations (chosen).** One URL template per site, picked
  per user. Adding a site is a line plus a test.
- URL template the user types: flexible, but a typo publishes broken links.
  Can be added later as a "custom" entry if asked for.
- Leave it to reading apps (they can link from `game`): no control for the
  person asking.

## Design

**Name:** "game link" in code and storage; the UI row reads "Link to".

**Destinations, in this order** (Cartridge is the default):

| Key | URL | Needs |
|---|---|---|
| `cartridge` | `https://cartridge.dev/game/{slug}` | slug |
| `postgame` | `https://postgame.at/games/{igdb}` | IGDB id (never the Steam id — `/games/620` is a different game) |
| `popfeed` | `https://popfeed.social/video_game/{slug}` | slug |
| `backloggd` | `https://backloggd.com/games/{slug}/` | slug |
| `steam` | `https://store.steampowered.com/app/{steam}` | Steam id |

Respawn (`respawn.social/game/{slug}/`) is left out: it 404s on the edition
records Cartridge's Steam-id lookup sometimes returns. Add it once that's fixed.

**Fallback:** if the id a destination needs is empty, use the Cartridge URL.
No live checks of the destination page (Cartridge and Backloggd return 200 for
unknown games anyway, so a check proves little).

**Data:** the Cartridge `getGame` response already carries `slug` and
`externalIds.igdb`; the client decodes `igdb` too. `game_cache` stores slug
and IGDB id instead of a finished page URL, and the URL is built when the
record is written. The migration may empty `game_cache` — it's a 24h cache.

**Preference:** a `game_link` column on `users`, default `cartridge`. `/api/me`
returns it; a new authenticated POST sets it, rejects unknown keys, then
reconciles so the user's live records switch straight away (Reconcile already
rewrites every live record in full). If that reconcile fails, the choice is
still saved (204) and the next sync applies it. `/api/me` reports `cartridge`
for a stored value that's no longer in the list.

**UI:** a "Link to" row with a native `<select>` of the destinations above, in
the signed-in panel below the sources list. The live hero card links to the
record's `embed.external.uri`, so the choice shows its effect.

## Left to the builder

Route name, column/type names, the select's styling (match the existing rows),
and where the destination list lives (one Go table; the frontend can take the
keys/labels from `/api/me` or hold its own copy).
