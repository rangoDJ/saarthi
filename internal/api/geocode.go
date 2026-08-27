package api

import (
	"net/http"
	"sync"
	"time"

	"github.com/rangoDJ/saarthi/internal/plugins/weather"
)

var geocodeClient = struct {
	once sync.Once
	c    *http.Client
}{}

func sharedGeocodeClient() *http.Client {
	geocodeClient.once.Do(func() { geocodeClient.c = &http.Client{Timeout: 5 * time.Second} })
	return geocodeClient.c
}

// handleWeatherGeocode lets the "Add widget" UI offer a city search instead
// of asking the user to already know their location's latitude/longitude —
// see weather.Geocode.
func (s *Server) handleWeatherGeocode(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query().Get("q")
	results, err := weather.Geocode(r.Context(), sharedGeocodeClient(), query)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"results": results})
}
