package agent

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"
)

const maxStreamBodyBytes = 64 << 10 // 64 KiB

// StreamRequest is the JSON body accepted by POST /agent/stream.
type StreamRequest struct {
	SessionID   string             `json:"session_id"`
	Message     string             `json:"message"`
	Profile     UserProfile        `json:"profile,omitempty"`
	AppApproval *AppApprovalSignal `json:"app_approval,omitempty"`
}

// AuthFunc authenticates an HTTP request and returns the caller's UserID.
type AuthFunc func(r *http.Request) (userID string, err error)

// SSEHandler serves POST /agent/stream emitting Server-Sent Events with periodic
// `: ping\n\n` keep-alives and context cancellation support.
type SSEHandler struct {
	Runtime      *Runtime
	Authenticate AuthFunc
	PingInterval time.Duration
}

// ServeHTTP handles POST /agent/stream.
func (h *SSEHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	if h.Authenticate == nil {
		w.Header().Set("WWW-Authenticate", `Bearer realm="twiggy"`)
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return
	}
	userID, err := h.Authenticate(r)
	if err != nil || strings.TrimSpace(userID) == "" {
		w.Header().Set("WWW-Authenticate", `Bearer realm="twiggy"`)
		http.Error(w, "unauthenticated", http.StatusUnauthorized)
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxStreamBodyBytes)
	var req StreamRequest
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(req.SessionID) == "" {
		http.Error(w, "session_id is required", http.StatusBadRequest)
		return
	}
	if req.AppApproval != nil {
		rawTok := ""
		if hdr := r.Header.Get("Authorization"); len(hdr) > 7 && strings.EqualFold(hdr[:7], "Bearer ") {
			rawTok = strings.TrimSpace(hdr[7:])
		}
		if rawTok != "" && !strings.HasPrefix(rawTok, "twg_ses_") {
			http.Error(w, "app_approval requires an interactive app session", http.StatusForbidden)
			return
		}
	}
	if req.AppApproval == nil && strings.TrimSpace(req.Message) == "" {
		http.Error(w, "message is required", http.StatusBadRequest)
		return
	}

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)

	var writeMu sync.Mutex
	writeSSE := func(raw string) error {
		writeMu.Lock()
		defer writeMu.Unlock()
		if _, err := fmt.Fprint(w, raw); err != nil {
			return err
		}
		flusher.Flush()
		return nil
	}

	// Send initial keep-alive comment immediately so clients know the stream is live.
	_ = writeSSE(": ping\n\n")

	pingInterval := h.PingInterval
	if pingInterval <= 0 {
		pingInterval = 15 * time.Second
	}
	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()

	done := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-done:
				return
			case <-r.Context().Done():
				return
			case <-ticker.C:
				if err := writeSSE(": ping\n\n"); err != nil {
					return
				}
			}
		}
	}()
	defer func() {
		close(done)
		wg.Wait()
	}()

	emit := func(ev Event) {
		if r.Context().Err() != nil {
			return
		}
		payload, err := json.Marshal(ev.Data)
		if err != nil {
			return
		}
		_ = writeSSE(fmt.Sprintf("event: %s\ndata: %s\n\n", ev.Type, payload))
	}

	_, _ = h.Runtime.RunTurn(r.Context(), TurnRequest{
		UserID:      userID,
		SessionID:   req.SessionID,
		Message:     req.Message,
		// Never trust client-supplied Profile on /agent/stream; authoritative profile is fetched server-side.
		AppApproval: req.AppApproval,
	}, emit)
}
