// Package systemaudit implements Kubernetes-style system audit logging.
//
// Every audited HTTP request produces an audit.k8s.io/v1 Event. Events are
// written as JSON lines to date-wise files (audit-YYYY-MM-DD.log) under a
// configurable directory so the log can be mounted on a persistent volume.
//
// The package mirrors the core ideas of Kubernetes API server audit logging:
//
//   - audit levels: None, Metadata, Request, RequestResponse
//   - a policy file with rules that match user, verb, resource, namespace,
//     non-resource URL and omitStages
//   - one Event per audit stage (RequestReceived, ResponseComplete, Panic)
//   - JSON log format, one Event per line
//   - date-wise files plus size/age/backup based retention
package systemaudit

import (
	"time"
)

const (
	// EventAPIVersion is the Kubernetes audit API version emitted in every event.
	EventAPIVersion = "audit.k8s.io/v1"

	// EventKind is the kind emitted in every event.
	EventKind = "Event"
)

// Level is the amount of detail recorded for an audit event.
type Level string

const (
	// LevelNone means do not log the event.
	LevelNone Level = "None"
	// LevelMetadata logs request metadata but no request/response bodies.
	LevelMetadata Level = "Metadata"
	// LevelRequest logs metadata plus the request body.
	LevelRequest Level = "Request"
	// LevelRequestResponse logs metadata plus request and response bodies.
	LevelRequestResponse Level = "RequestResponse"
)

// levelRank returns an ordinal for comparing audit levels.
func levelRank(l Level) int {
	switch l {
	case LevelMetadata:
		return 1
	case LevelRequest:
		return 2
	case LevelRequestResponse:
		return 3
	default:
		return 0
	}
}

// ParseLevel parses a level string, defaulting to Metadata for empty input.
func ParseLevel(raw string) Level {
	switch Level(raw) {
	case LevelNone, LevelMetadata, LevelRequest, LevelRequestResponse:
		return Level(raw)
	default:
		return LevelMetadata
	}
}

// Stage is the point in the request lifecycle at which the event was emitted.
type Stage string

const (
	// StageRequestReceived is emitted before the request handler runs.
	StageRequestReceived Stage = "RequestReceived"
	// StageResponseComplete is emitted after the response has been written.
	StageResponseComplete Stage = "ResponseComplete"
	// StagePanic is emitted if the request handler panics.
	StagePanic Stage = "Panic"
)

// Event is a Kubernetes-style audit event (audit.k8s.io/v1, kind=Event).
type Event struct {
	Kind       string `json:"kind"`
	APIVersion string `json:"apiVersion"`

	// Level is the detail level selected by the audit policy.
	Level Level `json:"level"`

	// AuditID uniquely identifies one request across its audit stages.
	AuditID string `json:"auditID"`

	// Stage identifies which lifecycle stage produced this event.
	Stage Stage `json:"stage"`

	// RequestURI is the raw request URI including the query string.
	RequestURI string `json:"requestURI"`

	// Verb is the Kubernetes-style verb: get, list, watch, create, update,
	// patch, delete, deletecollection.
	Verb string `json:"verb"`

	// User is the authenticated user, or system:anonymous.
	User             UserInfo  `json:"user"`
	ImpersonatedUser *UserInfo `json:"impersonatedUser,omitempty"`

	// SourceIPs contains the client IP addresses seen for the request.
	SourceIPs []string `json:"sourceIPs,omitempty"`

	// UserAgent is the client's User-Agent header.
	UserAgent string `json:"userAgent,omitempty"`

	// ObjectRef describes the resource affected by the request, when known.
	ObjectRef *ObjectReference `json:"objectRef,omitempty"`

	// ResponseStatus is populated at ResponseComplete and Panic stages.
	ResponseStatus *ResponseStatus `json:"responseStatus,omitempty"`

	// RequestObject is the (redacted) request body for Request and
	// RequestResponse levels.
	RequestObject interface{} `json:"requestObject,omitempty"`

	// ResponseObject is the (redacted) response body for RequestResponse.
	ResponseObject interface{} `json:"responseObject,omitempty"`

	// RequestReceivedTimestamp is when the request entered the audit middleware.
	RequestReceivedTimestamp time.Time `json:"requestReceivedTimestamp"`

	// StageTimestamp is when this particular stage event was created.
	StageTimestamp time.Time `json:"stageTimestamp"`

	// Annotations carries request correlation and authorization decision data.
	Annotations map[string]string `json:"annotations,omitempty"`
}

// UserInfo describes the authenticated identity.
type UserInfo struct {
	Username string              `json:"username"`
	UID      string              `json:"uid,omitempty"`
	Groups   []string            `json:"groups,omitempty"`
	Extra    map[string][]string `json:"extra,omitempty"`
}

// ObjectReference identifies the resource targeted by a request.
type ObjectReference struct {
	Resource        string `json:"resource,omitempty"`
	Namespace       string `json:"namespace,omitempty"`
	Name            string `json:"name,omitempty"`
	UID             string `json:"uid,omitempty"`
	APIGroup        string `json:"apiGroup,omitempty"`
	APIVersion      string `json:"apiVersion,omitempty"`
	ResourceVersion string `json:"resourceVersion,omitempty"`
	Subresource     string `json:"subresource,omitempty"`
}

// ResponseStatus is the Kubernetes-style status of the response.
type ResponseStatus struct {
	Metadata map[string]interface{} `json:"metadata,omitempty"`
	Status   string                 `json:"status,omitempty"` // Success or Failure
	Message  string                 `json:"message,omitempty"`
	Reason   string                 `json:"reason,omitempty"`
	Code     int32                  `json:"code,omitempty"`
}
