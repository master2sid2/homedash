package server

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/master2sid2/homedash/internal/source"
)

// stream returns the newest picture of a camera. "after" is the number of the
// picture the page already shows; 204 means there is nothing newer yet.
func (s *Server) stream(w http.ResponseWriter, r *http.Request) {
	f, err := s.Service.Engine.Source().CameraFrame(r.PathValue("id"))
	if errors.Is(err, source.ErrNoStream) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": err.Error(), "code": "no_stream"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": err.Error(), "code": "camera"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Frame-FPS", strconv.FormatFloat(f.FPS, 'f', -1, 64))
	seq := strconv.FormatInt(f.Seq, 10)
	if f.JPEG == nil || r.URL.Query().Get("after") == seq {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	w.Header().Set("X-Frame", seq)
	w.Header().Set("Content-Type", "image/jpeg")
	_, _ = w.Write(f.JPEG)
}
