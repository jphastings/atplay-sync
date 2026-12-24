// internal/api/sync_handlers.go
package api

import (
	"database/sql"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/jphastings/game-status/internal/db"
	"github.com/jphastings/game-status/internal/gamelink"
)

type SyncHandlers struct {
	Conn       *sql.DB
	Reconciler db.Reconciler
}

type orderRequest struct {
	Order []string `json:"order"`
}

var validSources = map[string]bool{db.SteamSource: true, db.DiscordSource: true}

func (h *SyncHandlers) SetOrder(w http.ResponseWriter, r *http.Request) {
	did, ok := DIDFromContext(r.Context())
	if !ok {
		http.Error(w, "not signed in", http.StatusUnauthorized)
		return
	}
	var body orderRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	seen := map[string]bool{}
	for _, source := range body.Order {
		if !validSources[source] || seen[source] {
			http.Error(w, "invalid or duplicate source in order", http.StatusBadRequest)
			return
		}
		seen[source] = true
	}

	if err := db.SetSourceOrder(r.Context(), h.Conn, did, body.Order); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if err := h.Reconciler.Reconcile(r.Context(), did, time.Now()); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type gameLinkRequest struct {
	GameLink string `json:"gameLink"`
}

func (h *SyncHandlers) SetGameLink(w http.ResponseWriter, r *http.Request) {
	did, ok := DIDFromContext(r.Context())
	if !ok {
		http.Error(w, "not signed in", http.StatusUnauthorized)
		return
	}
	var body gameLinkRequest
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !gamelink.Valid(body.GameLink) {
		http.Error(w, "invalid game link", http.StatusBadRequest)
		return
	}
	if err := db.SetGameLink(r.Context(), h.Conn, did, body.GameLink); err != nil {
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	// The choice is saved; if the PDS write fails, the next sync applies it.
	if err := h.Reconciler.Reconcile(r.Context(), did, time.Now()); err != nil {
		slog.Warn("reconcile after game link change failed", "did", did, "err", err)
	}
	w.WriteHeader(http.StatusNoContent)
}
