// internal/api/sync_handlers_test.go
package api

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	appdb "github.com/jphastings/game-status/internal/db"
)

func TestSetOrder_RejectsUnknownSource(t *testing.T) {
	conn, err := appdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()
	appdb.UpsertUser(context.Background(), conn, "did:plc:a")

	h := &SyncHandlers{Conn: conn}
	req := httptest.NewRequest(http.MethodPost, "/api/sync/order", strings.NewReader(`{"order":["steam","xbox"]}`))
	req = req.WithContext(context.WithValue(req.Context(), didContextKey, "did:plc:a"))
	rec := httptest.NewRecorder()

	h.SetOrder(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
}

func TestSetOrder_PersistsValidOrder(t *testing.T) {
	conn, err := appdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()
	ctx := context.Background()
	appdb.UpsertUser(ctx, conn, "did:plc:a")
	appdb.SetEnabled(ctx, conn, "did:plc:a", appdb.SteamSource, true)
	appdb.SetEnabled(ctx, conn, "did:plc:a", appdb.DiscordSource, true)

	h := &SyncHandlers{Conn: conn, Reconciler: &fakeReconciler{}}
	req := httptest.NewRequest(http.MethodPost, "/api/sync/order", strings.NewReader(`{"order":["discord","steam"]}`))
	req = req.WithContext(context.WithValue(req.Context(), didContextKey, "did:plc:a"))
	rec := httptest.NewRecorder()

	h.SetOrder(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	sources, err := appdb.ListEnabledSourcesByPriority(ctx, conn, "did:plc:a")
	if err != nil || len(sources) != 2 || sources[0] != "discord" || sources[1] != "steam" {
		t.Fatalf("got %v, %v, want [discord steam]", sources, err)
	}
}

func TestSetOrder_ReconcilesAfterPersisting(t *testing.T) {
	conn, err := appdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer conn.Close()
	ctx := context.Background()
	appdb.UpsertUser(ctx, conn, "did:plc:a")
	appdb.SetEnabled(ctx, conn, "did:plc:a", appdb.SteamSource, true)
	appdb.SetEnabled(ctx, conn, "did:plc:a", appdb.DiscordSource, true)

	reconciler := &fakeReconciler{}
	h := &SyncHandlers{Conn: conn, Reconciler: reconciler}
	req := httptest.NewRequest(http.MethodPost, "/api/sync/order", strings.NewReader(`{"order":["discord","steam"]}`))
	req = req.WithContext(context.WithValue(req.Context(), didContextKey, "did:plc:a"))
	rec := httptest.NewRecorder()

	h.SetOrder(rec, req)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if len(reconciler.calls) != 1 || reconciler.calls[0] != "did:plc:a" {
		t.Fatalf("Reconcile calls = %v, want one call for did:plc:a", reconciler.calls)
	}
}

func postGameLink(t *testing.T, conn *sql.DB, reconciler appdb.Reconciler, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := &SyncHandlers{Conn: conn, Reconciler: reconciler}
	req := httptest.NewRequest(http.MethodPost, "/api/sync/game-link", strings.NewReader(body))
	req = req.WithContext(context.WithValue(req.Context(), didContextKey, "did:plc:a"))
	rec := httptest.NewRecorder()
	h.SetGameLink(rec, req)
	return rec
}

func openUserDB(t *testing.T) *sql.DB {
	t.Helper()
	conn, err := appdb.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	appdb.UpsertUser(context.Background(), conn, "did:plc:a")
	return conn
}

func TestSetGameLink_RejectsUnknownDestination(t *testing.T) {
	conn := openUserDB(t)

	rec := postGameLink(t, conn, &fakeReconciler{}, `{"gameLink":"respawn"}`)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if got, _ := appdb.GetGameLink(context.Background(), conn, "did:plc:a"); got != "cartridge" {
		t.Fatalf("link = %q, want cartridge", got)
	}
}

func TestSetGameLink_PersistsThenReconciles(t *testing.T) {
	conn := openUserDB(t)
	reconciler := &fakeReconciler{}

	rec := postGameLink(t, conn, reconciler, `{"gameLink":"postgame"}`)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if got, _ := appdb.GetGameLink(context.Background(), conn, "did:plc:a"); got != "postgame" {
		t.Fatalf("link = %q, want postgame", got)
	}
	if !reflect.DeepEqual(reconciler.calls, []string{"did:plc:a"}) {
		t.Fatalf("reconcile calls = %v", reconciler.calls)
	}
}

func TestSetGameLink_SavedEvenIfReconcileFails(t *testing.T) {
	conn := openUserDB(t)

	rec := postGameLink(t, conn, &fakeReconciler{err: errors.New("pds down")}, `{"gameLink":"postgame"}`)

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if got, _ := appdb.GetGameLink(context.Background(), conn, "did:plc:a"); got != "postgame" {
		t.Fatalf("link = %q, want postgame", got)
	}
}
