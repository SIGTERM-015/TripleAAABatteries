package server

import (
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"strconv"
	"strings"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/app"
)

// NewHandler wires all JSON API routes and the embedded static web UI.
func NewHandler(a *app.App) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("/api/status", requireMethod(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, a.Status(r.Context()))
	}))

	mux.HandleFunc("/api/logs", requireMethod(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		n := 80
		if raw := strings.TrimSpace(r.URL.Query().Get("n")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 1000 {
				n = parsed
			}
		}
		writeJSON(w, http.StatusOK, app.LogsResponse{Lines: a.Logs(n)})
	}))

	mux.HandleFunc("/api/games/{appid}/enable", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		appID, err := parseAppID(r.PathValue("appid"))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decodeJSON(r, &req, false); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.Enabled == nil {
			writeError(w, http.StatusBadRequest, "falta el campo enabled")
			return
		}
		st, err := a.SetGameEnabled(r.Context(), appID, *req.Enabled)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/games/add", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			AppID int `json:"appid"`
		}
		if err := decodeJSON(r, &req, false); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.AppID <= 0 {
			writeError(w, http.StatusBadRequest, "appid inválido")
			return
		}
		st, err := a.AddGame(r.Context(), req.AppID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/games/{appid}/play", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		appID, err := parseAppID(r.PathValue("appid"))
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		st, err := a.PlayGame(r.Context(), appID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/engine/install", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.InstallEngine(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/engine/uninstall", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.UninstallEngine(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/engine/apply", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.ApplyEngine(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/steam/restart", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.RestartSteam(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/freeze", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Enabled *bool `json:"enabled"`
		}
		if err := decodeJSON(r, &req, false); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if req.Enabled == nil {
			writeError(w, http.StatusBadRequest, "falta el campo enabled")
			return
		}
		st, err := a.SetFreeze(r.Context(), *req.Enabled)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/downgrade", requireMethod(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.Downgrade(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	// Catch-all for unknown /api/* paths so they always return JSON errors.
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "ruta de API no encontrada")
	})

	sub, err := fs.Sub(webFS, "web")
	if err != nil {
		panic("embedded web FS missing: " + err.Error())
	}
	mux.Handle("/", http.FileServer(http.FS(sub)))

	return mux
}

func requireMethod(method string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != method {
			w.Header().Set("Allow", method)
			writeError(w, http.StatusMethodNotAllowed, "método HTTP no permitido")
			return
		}
		next(w, r)
	}
}

func parseAppID(raw string) (int, error) {
	id, err := strconv.Atoi(strings.TrimSpace(raw))
	if err != nil || id <= 0 {
		return 0, errors.New("appid inválido")
	}
	return id, nil
}

func decodeJSON(r *http.Request, dst any, allowEmpty bool) error {
	if r.Body == nil {
		if allowEmpty {
			return nil
		}
		return errors.New("cuerpo JSON vacío")
	}
	defer r.Body.Close()
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return errors.New("no se pudo leer el cuerpo de la petición")
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		if allowEmpty {
			return nil
		}
		return errors.New("cuerpo JSON vacío")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return errors.New("cuerpo JSON inválido")
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, app.ErrorResponse{Error: msg})
}
