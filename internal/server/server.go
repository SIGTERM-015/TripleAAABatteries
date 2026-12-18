package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/SIGTERM-015/TripleAAABatteries/internal/app"
)

// NewHandler wires all JSON API routes and the embedded static web UI.
func NewHandler(a *app.App) http.Handler {
	mux := http.NewServeMux()
	api := func(method string, fn http.HandlerFunc) http.HandlerFunc {
		return requireMethod(method, requireLocalRequest(fn))
	}

	mux.HandleFunc("/api/status", api(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, a.Status(r.Context()))
	}))

	mux.HandleFunc("/api/logs", api(http.MethodGet, func(w http.ResponseWriter, r *http.Request) {
		n := 80
		if raw := strings.TrimSpace(r.URL.Query().Get("n")); raw != "" {
			if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 && parsed <= 1000 {
				n = parsed
			}
		}
		writeJSON(w, http.StatusOK, app.LogsResponse{Lines: a.Logs(n)})
	}))

	mux.HandleFunc("/api/games/{appid}/enable", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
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

	mux.HandleFunc("/api/games/add", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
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

	mux.HandleFunc("/api/games/{appid}/play", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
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

	mux.HandleFunc("/api/engine/install", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		dlCtx, cancel := detachedForDownload(r.Context())
		defer cancel()
		st, err := a.InstallEngine(dlCtx)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/engine/uninstall", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.UninstallEngine(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/engine/apply", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.ApplyEngine(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/steam/restart", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
		st, err := a.RestartSteam(r.Context())
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, st)
	}))

	mux.HandleFunc("/api/freeze", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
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

	mux.HandleFunc("/api/downgrade", api(http.MethodPost, func(w http.ResponseWriter, r *http.Request) {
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

// requireLocalRequest blocks cross-site requests against the local API: the Host must be a
// loopback address (defeats DNS rebinding) and, when the browser sends an Origin, it must be
// our own loopback origin. Combined with requiring Content-Type: application/json on POSTs
// (which forces a CORS preflight the server never approves), other websites cannot drive it.
func requireLocalRequest(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		host := r.Host
		if h, _, err := net.SplitHostPort(host); err == nil {
			host = h
		}
		host = strings.Trim(host, "[]")
		if host != "127.0.0.1" && host != "localhost" && host != "::1" {
			writeError(w, http.StatusForbidden, "host no permitido")
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" {
			u, err := url.Parse(origin)
			if err != nil || u.Host != r.Host {
				writeError(w, http.StatusForbidden, "origen no permitido")
				return
			}
		}
		if r.Method == http.MethodPost {
			ct := r.Header.Get("Content-Type")
			if ct != "" && !strings.HasPrefix(strings.ToLower(ct), "application/json") {
				writeError(w, http.StatusUnsupportedMediaType, "Content-Type debe ser application/json")
				return
			}
		}
		next(w, r)
	}
}

// detachedForDownload keeps long downloads alive if the browser tab closes mid-request,
// bounded by its own timeout.
func detachedForDownload(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), 10*time.Minute)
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
