package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"testing"

	appdb "github.com/jphastings/game-status/internal/db"
)

func TestMeHandler_ReturnsClaimAndPrefs(t *testing.T) {
	conn, err := appdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()

	ctx := context.Background()
	appdb.UpsertUser(ctx, conn, "did:plc:abc")
	appdb.UpsertClaim(ctx, conn, appdb.Claim{DID: "did:plc:abc", Type: appdb.SteamSource, Subject: "765", DisplayName: "JP", ClaimURI: "x", RecordURI: "y"})
	appdb.SetEnabled(ctx, conn, "did:plc:abc", appdb.SteamSource, true)

	h := &MeHandler{Conn: conn}
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req = req.WithContext(context.WithValue(req.Context(), didContextKey, "did:plc:abc"))
	rec := httptest.NewRecorder()

	h.Get(rec, req)

	var got meResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if got.DID != "did:plc:abc" || got.SteamSubject == nil || *got.SteamSubject != "765" || !got.SteamEnabled {
		t.Fatalf("got %+v", got)
	}
	if got.DiscordSubject != nil || got.DiscordEnabled {
		t.Fatalf("got %+v, want no discord claim/enablement", got)
	}
	if len(got.SourceOrder) != 1 || got.SourceOrder[0] != appdb.SteamSource {
		t.Fatalf("got sourceOrder %v, want [steam]", got.SourceOrder)
	}
}

func getMe(t *testing.T, conn *sql.DB) meResponse {
	t.Helper()
	h := &MeHandler{Conn: conn}
	req := httptest.NewRequest(http.MethodGet, "/api/me", nil)
	req = req.WithContext(context.WithValue(req.Context(), didContextKey, "did:plc:a"))
	rec := httptest.NewRecorder()
	h.Get(rec, req)
	var got meResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	return got
}

func TestMeHandler_ReturnsGameLinkAndDestinations(t *testing.T) {
	conn := openUserDB(t)

	got := getMe(t, conn)

	if got.GameLink != "cartridge" {
		t.Fatalf("GameLink = %q", got.GameLink)
	}
	var ids []string
	for _, d := range got.GameLinks {
		if d.Label == "" {
			t.Fatalf("destination %q has no label", d.ID)
		}
		ids = append(ids, d.ID)
	}
	if want := []string{"cartridge", "postgame", "popfeed", "atmosphere", "backloggd", "steam"}; !reflect.DeepEqual(ids, want) {
		t.Fatalf("ids = %v, want %v", ids, want)
	}
}

func TestMeHandler_UnknownStoredGameLinkReportsDefault(t *testing.T) {
	conn := openUserDB(t)
	appdb.SetGameLink(context.Background(), conn, "did:plc:a", "respawn")

	if got := getMe(t, conn); got.GameLink != "cartridge" {
		t.Fatalf("GameLink = %q, want cartridge", got.GameLink)
	}
}
