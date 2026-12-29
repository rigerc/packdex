package catalog

import (
	"fmt"
	"time"
)

// Error codes of the catalog service that change what Auto does.
const (
	serviceAmbiguous   = "ambiguous"
	serviceConflict    = "conflict"
	serviceValidation  = "validation_failed"
	serviceNotFound    = "not_found"
	serviceRateLimited = "rate_limited"
	serviceUnavailable = "service_unavailable"
	serviceRetired     = "api_version_retired"
)

// ServiceError is an error response of a catalog service. Clients wrap it in a
// *model.Error, so Auto can classify it without knowing the client.
type ServiceError struct {
	Status     int
	APICode    string // the service's stable code; "" when the body had none
	Message    string
	RetryAfter time.Duration
	Candidates []Identity // with "ambiguous"
}

// Error implements error.
func (e *ServiceError) Error() string {
	text := fmt.Sprintf("HTTP %d", e.Status)
	if e.APICode != "" {
		text += " " + e.APICode
	}
	if e.Message != "" {
		text += ": " + e.Message
	}
	return text
}
