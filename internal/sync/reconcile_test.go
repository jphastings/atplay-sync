// internal/sync/reconcile_test.go
package sync

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	appdb "github.com/jphastings/game-status/internal/db"
)

func TestParseAtURI(t *testing.T) {
	cases := []struct {
		name                              string
		uri                               string
		wantDID, wantCollection, wantRkey string
		wantOK                            bool
	}{
		{"valid", "at://did:plc:abc/games.gamesgamesgamesgames.game/gta5", "did:plc:abc", "games.gamesgamesgamesgames.game", "gta5", true},
		{"missing prefix", "did:plc:abc/games.gamesgamesgamesgames.game/gta5", "", "", "", false},
		{"too few segments", "at://did:plc:abc/games.gamesgamesgamesgames.game", "", "", "", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			did, collection, rkey, ok := parseAtURI(c.uri)
			if did != c.wantDID || collection != c.wantCollection || rkey != c.wantRkey || ok != c.wantOK {
				t.Fatalf("parseAtURI(%q) = (%q,%q,%q,%v), want (%q,%q,%q,%v)",
					c.uri, did, collection, rkey, ok, c.wantDID, c.wantCollection, c.wantRkey, c.wantOK)
			}
		})
	}
}

func TestReconcile_SameGame_HighestPrioritySourceWins(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)   // default priority 0
	appdb.SetEnabled(ctx, conn, did, appdb.DiscordSource, true) // default priority 1
	steamStart := time.Now().Add(-30 * time.Minute)
	discordStart := time.Now().Add(-5 * time.Minute)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", steamStart)
	appdb.SetSessionStart(ctx, conn, did, appdb.DiscordSource, "570", discordStart) // same game, both sources

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Name: "Dota 2"},
	}}
	// A leftover record for this exact game is already live — Put must still
	// refresh it (bumping staleAt), and it must not be deleted.
	writer := &fakeWriter{live: map[string][]StatusEntry{did: {{Rkey: "dota2", StaleAt: time.Now().Add(time.Hour)}}}}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 || writer.puts[0].rkey != "dota2" {
		t.Fatalf("got puts=%+v, want one put for rkey dota2", writer.puts)
	}
	if got, want := writer.puts[0].status.CreatedAt, steamStart.UTC().Format(time.RFC3339); got != want {
		t.Fatalf("got createdAt=%s, want Steam's (higher priority) start time %s", got, want)
	}
	if len(writer.deletes) != 0 {
		t.Fatalf("got deletes=%+v, want none — the live record for this game is still desired", writer.deletes)
	}
}

func TestReconcile_DifferentGames_BothPublished(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetEnabled(ctx, conn, did, appdb.DiscordSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())
	appdb.SetSessionStart(ctx, conn, did, appdb.DiscordSource, "271590", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570":    {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Name: "Dota 2"},
		"271590": {URI: "at://cartridge/games.gamesgamesgamesgames.game/gta5", Name: "GTA V"},
	}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	gotRkeys := map[string]bool{}
	for _, p := range writer.puts {
		gotRkeys[p.rkey] = true
	}
	if len(writer.puts) != 2 || !gotRkeys["dota2"] || !gotRkeys["gta5"] {
		t.Fatalf("got puts=%+v, want one each for dota2 and gta5", writer.puts)
	}
}

func TestReconcile_FallsThroughWhenTopSourceUnresolvable(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetEnabled(ctx, conn, did, appdb.DiscordSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "999999", time.Now()) // unresolvable
	appdb.SetSessionStart(ctx, conn, did, appdb.DiscordSource, "271590", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{"271590": {URI: "at://cartridge/games.gamesgamesgamesgames.game/gta5", Name: "GTA V"}}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 || writer.puts[0].rkey != "gta5" {
		t.Fatalf("got puts=%+v, want Discord's game (Steam unresolvable)", writer.puts)
	}
}

func TestReconcile_DisabledSourceIgnoredEvenIfPlaying(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, false)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	// A record from before the source was disabled is still live — disabling
	// must tear it down even though nothing is "desired" to replace it.
	writer := &fakeWriter{live: map[string][]StatusEntry{did: {{Rkey: "leftover", StaleAt: time.Now().Add(time.Hour)}}}}
	r := &Reconciler{Conn: conn, Resolver: fakeResolver{}, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 0 || len(writer.deletes) != 1 || writer.deletes[0] != (recordedDelete{did: did, rkey: "leftover"}) {
		t.Fatalf("got puts=%+v deletes=%+v, want a delete of leftover (source disabled)", writer.puts, writer.deletes)
	}
}

func TestReconcile_NobodyPlaying_Deletes(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)

	writer := &fakeWriter{live: map[string][]StatusEntry{did: {{Rkey: "leftover", StaleAt: time.Now().Add(time.Hour)}}}}
	r := &Reconciler{Conn: conn, Resolver: fakeResolver{}, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.deletes) != 1 || writer.deletes[0] != (recordedDelete{did: did, rkey: "leftover"}) {
		t.Fatalf("got deletes=%+v, want [{%s leftover}]", writer.deletes, did)
	}
}

func TestReconcile_GameSwitch_DeletesOldPutsNew(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "271590", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"271590": {URI: "at://cartridge/games.gamesgamesgamesgames.game/gta5", Name: "GTA V"},
	}}
	// Simulates: was playing a different game a moment ago (still live on the
	// PDS), session_starts now says the new one.
	writer := &fakeWriter{live: map[string][]StatusEntry{did: {{Rkey: "old-game", StaleAt: time.Now().Add(time.Hour)}}}}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 || writer.puts[0].rkey != "gta5" {
		t.Fatalf("got puts=%+v, want one put for gta5", writer.puts)
	}
	if len(writer.deletes) != 1 || writer.deletes[0] != (recordedDelete{did: did, rkey: "old-game"}) {
		t.Fatalf("got deletes=%+v, want one delete for old-game", writer.deletes)
	}
}

func TestReconcile_ForeignViaRecord_NotDeleted(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)

	writer := &fakeWriter{live: map[string][]StatusEntry{did: {{Rkey: "someone-elses-game", StaleAt: time.Now().Add(time.Hour), Via: "a-different-instance.example"}}}}
	r := &Reconciler{Conn: conn, Resolver: fakeResolver{}, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.deletes) != 0 {
		t.Fatalf("got deletes=%+v, want none — this record belongs to a different via, not ours to touch", writer.deletes)
	}
}

func TestReconcile_ExtraPopulatesStateDetailsAndParty(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.DiscordSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.DiscordSource, "570", time.Now())
	extra := SessionExtra{
		State: "Ranked", Details: "Diamond II", DetailsStartedAt: "2026-08-31T10:00:00Z", DetailsEndsAt: "2026-08-31T10:30:00Z",
		PartyID: "party-1", PartyCurrent: 2, PartyMax: 5, PartyDIDs: []string{"did:plc:a", "did:plc:b"},
	}
	extraJSON, _ := json.Marshal(extra)
	if err := appdb.SetSessionExtra(ctx, conn, did, appdb.DiscordSource, string(extraJSON)); err != nil {
		t.Fatalf("SetSessionExtra: %v", err)
	}

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Name: "Dota 2"},
	}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 {
		t.Fatalf("got puts=%+v, want 1", writer.puts)
	}
	status := writer.puts[0].status
	if status.State != "Ranked" || status.Details == nil ||
		status.Details.Event != "Diamond II" || status.Details.StartedAt != "2026-08-31T10:00:00Z" || status.Details.EndsAt != "2026-08-31T10:30:00Z" {
		t.Fatalf("got state=%q details=%+v, want Ranked / {Diamond II 2026-08-31T10:00:00Z 2026-08-31T10:30:00Z}", status.State, status.Details)
	}
	if status.Playing.ID != "party-1" || status.Playing.Party == nil {
		t.Fatalf("got Playing=%+v, want party-1 with a Party", status.Playing)
	}
	if status.Playing.Party.Current != 2 || status.Playing.Party.Max != 5 || len(status.Playing.Party.DIDs) != 2 {
		t.Fatalf("got Party=%+v, want current=2 max=5 dids=2", status.Playing.Party)
	}
}

func TestReconcile_NoExtra_PlayingEmpty(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Name: "Dota 2"},
	}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 {
		t.Fatalf("got puts=%+v, want 1", writer.puts)
	}
	status := writer.puts[0].status
	if status.State != "" || status.Details != nil || status.Playing.Party != nil {
		t.Fatalf("got status=%+v, want empty State/Details/Party (Steam never sets Extra)", status)
	}
}

func TestComputeDesired_ResolvedAndClaimsRkey_Synced(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Name: "Dota 2"},
	}}
	_, outcomes, err := ComputeDesired(ctx, conn, resolver, did, time.Now())
	if err != nil {
		t.Fatalf("ComputeDesired: %v", err)
	}
	if len(outcomes) != 1 || outcomes[0] != (SourceOutcome{Source: appdb.SteamSource, Status: OutcomeSynced, GameName: "Dota 2"}) {
		t.Fatalf("got %+v, want a single synced Dota 2 outcome for steam", outcomes)
	}
}

func TestComputeDesired_UnresolvedGame_UnknownWithRawName(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "999999", time.Now())
	appdb.SetSessionRawName(ctx, conn, did, appdb.SteamSource, "Some Unreleased Game")

	_, outcomes, err := ComputeDesired(ctx, conn, fakeResolver{}, did, time.Now())
	if err != nil {
		t.Fatalf("ComputeDesired: %v", err)
	}
	if len(outcomes) != 1 || outcomes[0] != (SourceOutcome{Source: appdb.SteamSource, Status: OutcomeUnknown, GameName: "Some Unreleased Game"}) {
		t.Fatalf("got %+v, want a single unknown outcome carrying the raw reported name", outcomes)
	}
}

type fakeBroadcaster struct {
	published map[string][]SourceOutcome
}

func (f *fakeBroadcaster) Publish(did string, outcomes []SourceOutcome) {
	if f.published == nil {
		f.published = map[string][]SourceOutcome{}
	}
	f.published[did] = outcomes
}

func TestReconcile_PublishesOutcomesToBroadcaster(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Name: "Dota 2"},
	}}
	broadcaster := &fakeBroadcaster{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: &fakeWriter{}, Broadcaster: broadcaster}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	got := broadcaster.published[did]
	if len(got) != 1 || got[0] != (SourceOutcome{Source: appdb.SteamSource, Status: OutcomeSynced, GameName: "Dota 2"}) {
		t.Fatalf("got published=%+v, want a single synced Dota 2 outcome", got)
	}
}

func TestUpdateSession_Playing_PersistsRawName(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)

	r := &Reconciler{Conn: conn, Resolver: fakeResolver{}, Writer: &fakeWriter{}}
	if err := UpdateSession(ctx, conn, r, did, appdb.SteamSource, true, "570", "Dota 2", SessionExtra{}, time.Now()); err != nil {
		t.Fatalf("UpdateSession: %v", err)
	}

	row, err := appdb.GetSessionStart(ctx, conn, did, appdb.SteamSource)
	if err != nil {
		t.Fatalf("GetSessionStart: %v", err)
	}
	if row == nil || row.RawName != "Dota 2" {
		t.Fatalf("got %+v, want RawName Dota 2", row)
	}
}

// concurrencyTrackingWriter wraps fakeWriter's bookkeeping with a
// deliberately-widened critical section in ListStatuses (every Reconcile
// call passes through it unconditionally, regardless of whether the did has
// any session) — used to prove Reconcile calls for the same Reconciler
// never actually overlap once serialized.
type concurrencyTrackingWriter struct {
	fakeWriter
	mu        sync.Mutex
	active    int
	maxActive int
}

func (w *concurrencyTrackingWriter) ListStatuses(ctx context.Context, did string) ([]StatusEntry, error) {
	w.mu.Lock()
	w.active++
	if w.active > w.maxActive {
		w.maxActive = w.active
	}
	w.mu.Unlock()

	time.Sleep(20 * time.Millisecond) // wide enough that any real overlap reliably shows up

	w.mu.Lock()
	w.active--
	w.mu.Unlock()

	return w.fakeWriter.ListStatuses(ctx, did)
}

func TestReconcile_SerializedAcrossConcurrentCallsForSameDID(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)

	writer := &concurrencyTrackingWriter{}
	r := &Reconciler{Conn: conn, Resolver: fakeResolver{}, Writer: writer}

	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := r.Reconcile(ctx, did, time.Now()); err != nil {
				t.Errorf("Reconcile: %v", err)
			}
		}()
	}
	wg.Wait()

	if writer.maxActive > 1 {
		t.Fatalf("got max concurrent Reconcile executions = %d, want 1 (not serialized)", writer.maxActive)
	}
}

// blockingWriter stands in for a PDS that accepts the connection and then
// never answers — the case that, before Reconcile bounded its own context,
// could hold the reconcile lock indefinitely and wedge every other account's
// sync behind it.
type blockingWriter struct{ fakeWriter }

func (w *blockingWriter) ListStatuses(ctx context.Context, did string) ([]StatusEntry, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestReconcile_HungPDSCall_TimesOutRatherThanBlockingForever(t *testing.T) {
	restore := reconcileTimeout
	reconcileTimeout = 50 * time.Millisecond
	t.Cleanup(func() { reconcileTimeout = restore })

	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)

	r := &Reconciler{Conn: conn, Resolver: fakeResolver{}, Writer: &blockingWriter{}}

	err := r.Reconcile(ctx, did, time.Now())
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Reconcile err = %v, want it to wrap context.DeadlineExceeded", err)
	}
}

func TestReconcile_UnresolvableGameURI_Skipped(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{"570": {URI: "not-an-at-uri", Name: "Broken"}}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 0 {
		t.Fatalf("got puts=%+v, want none — a malformed game URI can't be published", writer.puts)
	}
}

func TestComputeDesired_OnlineWithNoSession_Idle(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSourceOnline(ctx, conn, did, appdb.SteamSource, true)

	_, outcomes, err := ComputeDesired(ctx, conn, fakeResolver{}, did, time.Now())
	if err != nil {
		t.Fatalf("ComputeDesired: %v", err)
	}
	if len(outcomes) != 1 || outcomes[0] != (SourceOutcome{Source: appdb.SteamSource, Status: OutcomeIdle}) {
		t.Fatalf("got %+v, want steam idle — online, nothing running", outcomes)
	}
}

func TestComputeDesired_OfflineWithNoSession_Offline(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)

	_, outcomes, err := ComputeDesired(ctx, conn, fakeResolver{}, did, time.Now())
	if err != nil {
		t.Fatalf("ComputeDesired: %v", err)
	}
	if len(outcomes) != 1 || outcomes[0] != (SourceOutcome{Source: appdb.SteamSource, Status: OutcomeOffline}) {
		t.Fatalf("got %+v, want steam offline", outcomes)
	}
}

func TestComputeDesired_SameGameTwoSources_MatchedAndSynced(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)   // priority 0
	appdb.SetEnabled(ctx, conn, did, appdb.DiscordSource, true) // priority 1
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())
	appdb.SetSessionStart(ctx, conn, did, appdb.DiscordSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Name: "Dota 2"},
	}}
	_, outcomes, err := ComputeDesired(ctx, conn, resolver, did, time.Now())
	if err != nil {
		t.Fatalf("ComputeDesired: %v", err)
	}
	// Both understand the game; only the higher-priority one is publishing.
	want := map[SourceOutcome]bool{
		{Source: appdb.SteamSource, Status: OutcomeSynced, GameName: "Dota 2"}:    true,
		{Source: appdb.DiscordSource, Status: OutcomeMatched, GameName: "Dota 2"}: true,
	}
	if len(outcomes) != 2 || !want[outcomes[0]] || !want[outcomes[1]] {
		t.Fatalf("got %+v, want steam synced + discord matched", outcomes)
	}
}

func TestComputeDesired_DisabledSource_AbsentFromOutcomes(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, false)
	appdb.SetSourceOnline(ctx, conn, did, appdb.SteamSource, true)

	_, outcomes, err := ComputeDesired(ctx, conn, fakeResolver{}, did, time.Now())
	if err != nil {
		t.Fatalf("ComputeDesired: %v", err)
	}
	// Online or not, a source the user has switched off says nothing at all
	// — that's the difference between no dot and an offline dot.
	if len(outcomes) != 0 {
		t.Fatalf("got %+v, want none — a disabled source is hidden entirely", outcomes)
	}
}

func TestReconcile_EmbedLinksToCartridgeByDefault(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Slug: "dota-2", IGDBID: "2963", SteamID: "570", Name: "Dota 2"},
	}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 {
		t.Fatalf("puts = %+v, want one", writer.puts)
	}
	if got, want := writer.puts[0].status.Embed.External.URI, "https://cartridge.dev/game/dota-2"; got != want {
		t.Fatalf("embed URI = %q, want %q", got, want)
	}
}

func TestReconcile_EmbedFollowsUsersGameLink(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetGameLink(ctx, conn, did, "postgame")
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Slug: "dota-2", IGDBID: "2963", SteamID: "570", Name: "Dota 2"},
	}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 {
		t.Fatalf("puts = %+v, want one", writer.puts)
	}
	if got, want := writer.puts[0].status.Embed.External.URI, "https://postgame.at/games/2963"; got != want {
		t.Fatalf("embed URI = %q, want %q", got, want)
	}
}

func TestReconcile_GameLinkFallsBackWhenIDMissing(t *testing.T) {
	ctx := context.Background()
	conn := openTestDB(t)
	did := "did:plc:a"
	appdb.UpsertUser(ctx, conn, did)
	appdb.SetGameLink(ctx, conn, did, "postgame")
	appdb.SetEnabled(ctx, conn, did, appdb.SteamSource, true)
	appdb.SetSessionStart(ctx, conn, did, appdb.SteamSource, "570", time.Now())

	resolver := fakeResolver{games: map[string]*appdb.CachedGame{
		"570": {URI: "at://cartridge/games.gamesgamesgamesgames.game/dota2", Slug: "dota-2", SteamID: "570", Name: "Dota 2"},
	}}
	writer := &fakeWriter{}
	r := &Reconciler{Conn: conn, Resolver: resolver, Writer: writer}

	if err := r.Reconcile(ctx, did, time.Now()); err != nil {
		t.Fatalf("Reconcile: %v", err)
	}
	if len(writer.puts) != 1 {
		t.Fatalf("puts = %+v, want one", writer.puts)
	}
	if got, want := writer.puts[0].status.Embed.External.URI, "https://cartridge.dev/game/dota-2"; got != want {
		t.Fatalf("embed URI = %q, want %q", got, want)
	}
}
