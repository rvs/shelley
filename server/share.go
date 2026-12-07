package server

import (
	"encoding/json"
	"net/http"

	"shelley.exe.dev/sharing"
)

// Everything Shelley does with the host's share service goes through
// package sharing. The service is optional.
func shareAvailable() bool { return sharing.Local().Available() }

func (s *Server) registerShareRoutes(api *http.ServeMux) {
	api.HandleFunc("GET /api/share", s.handleShareInfo)
	api.HandleFunc("POST /api/share/publish", s.handleSharePublish)
	s.registerSharedPagesRoutes(api)
}

// handleShareInfo tells the UI whether to offer sharing.
func (s *Server) handleShareInfo(w http.ResponseWriter, r *http.Request) {
	if !shareAvailable() {
		writeJSON(w, http.StatusOK, map[string]any{"available": false})
		return
	}
	me, err := sharing.Local().Me(r.Context())
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	me["available"] = true
	writeJSON(w, http.StatusOK, me)
}

// handleSharePublish publishes files from the UI as a page. Publishing the
// same content again returns the page as it is.
func (s *Server) handleSharePublish(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Title          string            `json:"title"`
		ConversationID string            `json:"conversation_id"`
		Files          map[string]string `json:"files"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	out, err := sharing.Local().Publish(r.Context(), req.Title, req.ConversationID, req.Files)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.Write(out)
}
