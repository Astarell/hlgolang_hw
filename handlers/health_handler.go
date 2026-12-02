package handlers

import "net/http"

type ReadinessChecker interface {
	Ready() bool
	Enabled() bool
}

func Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func Ready(checker ReadinessChecker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		status := http.StatusOK
		state := "ready"
		storageEnabled := false
		if checker != nil {
			storageEnabled = checker.Enabled()
			if !checker.Ready() {
				status = http.StatusServiceUnavailable
				state = "not_ready"
			}
		} else {
			status = http.StatusServiceUnavailable
			state = "not_ready"
		}

		writeJSON(w, status, map[string]any{
			"status":          state,
			"storage_enabled": storageEnabled,
		})
	}
}
