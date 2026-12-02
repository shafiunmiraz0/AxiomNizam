package systemaudit

import (
	"bytes"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"axiomnizam.bitbd.net/axiomnizam/internal/auth"
	"axiomnizam.bitbd.net/axiomnizam/internal/logging"
	"axiomnizam.bitbd.net/axiomnizam/internal/utils"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// Middleware returns a Gin middleware that emits Kubernetes-style audit
// events for every request. It should be registered as a global middleware,
// after the request-ID middleware so annotations can carry the correlation ID.
func (l *Logger) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if l == nil {
			c.Next()
			return
		}
		if l.SkipPath(c.Request.URL.Path) {
			c.Next()
			return
		}

		start := time.Now()
		ev := l.baseEvent(c, start)

		// Capture request bodies up front, because the handler consumes them.
		var reqBody []byte
		if l.wantsBody(&ev, LevelRequest) {
			reqBody = captureRequestBody(c, l.cfg.MaxBodyBytes)
		}

		// Tee response bytes only when the policy asks for RequestResponse.
		var respCapture *bodyCaptureWriter
		if l.wantsBody(&ev, LevelRequestResponse) {
			respCapture = &bodyCaptureWriter{
				ResponseWriter: c.Writer,
				limit:          int(l.cfg.MaxBodyBytes),
			}
			c.Writer = respCapture
		}

		// RequestReceived stage. Bodies are intentionally not attached here;
		// they are attached on ResponseComplete where the level is evaluated
		// with the authenticated user.
		ev.Stage = StageRequestReceived
		ev.StageTimestamp = start
		if level, omit := l.LevelFor(&ev); !omit && level != LevelNone {
			l.Record(ev)
		}

		// Ensure a panic still produces an audit event. Re-panic so
		// gin.Recovery (registered outside this middleware) can handle it.
		defer func() {
			if rec := recover(); rec != nil {
				ev.Stage = StagePanic
				ev.StageTimestamp = time.Now()
				ev.ResponseStatus = responseStatus(http.StatusInternalServerError, fmt.Sprintf("panic: %v", rec))
				l.completeEvent(c, &ev, reqBody, respCapture)
				panic(rec)
			}
		}()

		c.Next()

		ev.Stage = StageResponseComplete
		ev.StageTimestamp = time.Now()
		code := c.Writer.Status()
		if code == 0 {
			code = http.StatusOK
		}
		ev.ResponseStatus = responseStatus(code, "")
		l.completeEvent(c, &ev, reqBody, respCapture)
	}
}

func (l *Logger) baseEvent(c *gin.Context, start time.Time) Event {
	return Event{
		Kind:                     EventKind,
		APIVersion:               EventAPIVersion,
		AuditID:                  uuid.NewString(),
		RequestURI:               c.Request.URL.RequestURI(),
		Verb:                     verbFor(c),
		User:                     userInfo(c),
		SourceIPs:                sourceIPs(c),
		UserAgent:                c.GetHeader("User-Agent"),
		ObjectRef:                objectRefFor(c),
		RequestReceivedTimestamp: start,
		Annotations:              map[string]string{},
	}
}

func (l *Logger) completeEvent(c *gin.Context, ev *Event, reqBody []byte, resp *bodyCaptureWriter) {
	ev.User = userInfo(c)
	ev.SourceIPs = sourceIPs(c)

	code := http.StatusOK
	if ev.ResponseStatus != nil && ev.ResponseStatus.Code > 0 {
		code = int(ev.ResponseStatus.Code)
	}
	for k, v := range buildAnnotations(c, code) {
		ev.Annotations[k] = v
	}

	level, omit := l.LevelFor(ev)
	if omit || level == LevelNone {
		return
	}
	ev.Level = level

	if levelRank(level) >= levelRank(LevelRequest) && len(reqBody) > 0 {
		ev.RequestObject = parseAndRedact(reqBody)
	}
	if levelRank(level) >= levelRank(LevelRequestResponse) && resp != nil && resp.buf.Len() > 0 {
		ev.ResponseObject = parseAndRedact(resp.buf.Bytes())
	}

	l.Record(*ev)
}

func verbFor(c *gin.Context) string {
	method := strings.ToUpper(c.Request.Method)
	path := c.Request.URL.Path

	// apply is an update/patch in Kubernetes terms.
	if method == http.MethodPost && strings.HasSuffix(path, "/apply") {
		return "patch"
	}

	switch method {
	case http.MethodGet, http.MethodHead:
		if strings.EqualFold(c.Query("watch"), "true") || c.Query("watch") == "1" {
			return "watch"
		}
		return "get"
	case http.MethodPost:
		return "create"
	case http.MethodPut:
		return "update"
	case http.MethodPatch:
		return "patch"
	case http.MethodDelete:
		if c.Param("name") == "" && c.Param("id") == "" {
			return "deletecollection"
		}
		return "delete"
	default:
		return strings.ToLower(method)
	}
}

func objectRefFor(c *gin.Context) *ObjectReference {
	kind := strings.TrimSpace(c.Param("kind"))
	name := strings.TrimSpace(c.Param("name"))
	if name == "" {
		name = strings.TrimSpace(c.Param("id"))
	}
	namespace := strings.TrimSpace(c.Param("namespace"))

	if kind == "" && name == "" && namespace == "" {
		return nil
	}

	resource := strings.ToLower(kind)
	if resource == "" {
		resource = inferResourceFromRoute(c.FullPath())
	}

	ref := &ObjectReference{
		Resource:    resource,
		Namespace:   namespace,
		Name:        name,
		Subresource: subresourceFromRoute(c.FullPath()),
	}

	// Derive API group/version from /api/v1/... or /apis/<group>/<version>/...
	segments := strings.Split(strings.Trim(c.Request.URL.Path, "/"), "/")
	if len(segments) >= 2 && segments[0] == "api" {
		ref.APIVersion = segments[1]
	}
	if len(segments) >= 3 && segments[0] == "apis" {
		ref.APIGroup = segments[1]
		ref.APIVersion = segments[2]
	}

	return ref
}

func inferResourceFromRoute(fullPath string) string {
	if fullPath == "" {
		return ""
	}
	segments := strings.Split(strings.Trim(fullPath, "/"), "/")
	for i, segment := range segments {
		if strings.HasPrefix(segment, ":") && i > 0 {
			previous := segments[i-1]
			if previous != "" && !strings.HasPrefix(previous, ":") {
				return strings.ToLower(previous)
			}
		}
	}
	return ""
}

func subresourceFromRoute(fullPath string) string {
	if fullPath == "" {
		return ""
	}
	segments := strings.Split(strings.Trim(fullPath, "/"), "/")
	for i, segment := range segments {
		if segment == ":kind" && i+2 < len(segments) {
			next := segments[i+2]
			if next != "" && !strings.HasPrefix(next, ":") {
				return next
			}
		}
	}
	return ""
}

func userInfo(c *gin.Context) UserInfo {
	info := UserInfo{Username: "system:anonymous"}

	if claims := auth.GetUser(c); claims != nil {
		switch {
		case claims.PreferredUsername != "":
			info.Username = claims.PreferredUsername
		case claims.Sub != "":
			info.Username = claims.Sub
		}
		info.UID = claims.Sub
		info.Groups = claims.RolesList()
		if claims.Email != "" {
			info.Extra = map[string][]string{"email": {claims.Email}}
		}
	} else if username := c.GetString("username"); username != "" {
		info.Username = username
	}

	if len(info.Groups) == 0 {
		if value, ok := c.Get("roles"); ok {
			if roles, ok := value.([]string); ok {
				info.Groups = roles
			}
		}
	}
	return info
}

func sourceIPs(c *gin.Context) []string {
	seen := make(map[string]struct{})
	ips := make([]string, 0, 3)
	add := func(raw string) {
		ip := strings.TrimSpace(raw)
		if ip == "" {
			return
		}
		if _, exists := seen[ip]; exists {
			return
		}
		seen[ip] = struct{}{}
		ips = append(ips, ip)
	}

	if xff := c.GetHeader("X-Forwarded-For"); xff != "" {
		for _, part := range strings.Split(xff, ",") {
			add(part)
		}
	}
	add(utils.RealIP(c))

	if host, _, err := net.SplitHostPort(c.Request.RemoteAddr); err == nil {
		add(host)
	} else {
		add(c.Request.RemoteAddr)
	}
	return ips
}

func buildAnnotations(c *gin.Context, code int) map[string]string {
	annotations := map[string]string{}

	if requestID := logging.RequestIDFromContext(c.Request.Context()); requestID != "" {
		annotations["axiomnizam.io/request-id"] = requestID
	}
	if route := c.FullPath(); route != "" {
		annotations["axiomnizam.io/route"] = route
	}
	if claims := auth.GetUser(c); claims != nil {
		if roles := claims.RolesList(); len(roles) > 0 {
			annotations["axiomnizam.io/roles"] = strings.Join(roles, ",")
		}
	}

	decision := "allow"
	reason := ""
	switch code {
	case http.StatusUnauthorized:
		decision = "forbid"
		reason = "unauthenticated"
	case http.StatusForbidden:
		decision = "forbid"
		reason = "forbidden"
	}
	annotations["authorization.k8s.io/decision"] = decision
	if reason != "" {
		annotations["authorization.k8s.io/reason"] = reason
	}
	return annotations
}

func responseStatus(code int, message string) *ResponseStatus {
	if code <= 0 {
		code = http.StatusOK
	}
	status := &ResponseStatus{
		Code:    int32(code),
		Status:  "Success",
		Message: message,
	}
	if code >= 400 {
		status.Status = "Failure"
	}

	switch code {
	case http.StatusBadRequest:
		status.Reason = "BadRequest"
	case http.StatusUnauthorized:
		status.Reason = "Unauthorized"
	case http.StatusForbidden:
		status.Reason = "Forbidden"
	case http.StatusNotFound:
		status.Reason = "NotFound"
	case http.StatusConflict:
		status.Reason = "Conflict"
	case http.StatusUnprocessableEntity:
		status.Reason = "Invalid"
	case http.StatusTooManyRequests:
		status.Reason = "TooManyRequests"
	case http.StatusInternalServerError:
		status.Reason = "InternalError"
	case http.StatusBadGateway:
		status.Reason = "BadGateway"
	case http.StatusServiceUnavailable:
		status.Reason = "ServiceUnavailable"
	case http.StatusGatewayTimeout:
		status.Reason = "Timeout"
	default:
		if code >= 500 {
			status.Reason = "InternalError"
		}
	}
	return status
}

func captureRequestBody(c *gin.Context, max int64) []byte {
	if c.Request == nil || c.Request.Body == nil || max <= 0 {
		return nil
	}

	contentType := strings.ToLower(c.GetHeader("Content-Type"))
	if contentType != "" && !strings.Contains(contentType, "json") {
		return nil
	}

	original := c.Request.Body
	data, err := io.ReadAll(io.LimitReader(original, max+1))
	if err != nil {
		// Restore whatever was read so the handler still sees the body.
		c.Request.Body = &replayBody{Reader: io.MultiReader(bytes.NewReader(data), original), Closer: original}
		return nil
	}

	// Restore the full body for downstream handlers.
	c.Request.Body = &replayBody{Reader: io.MultiReader(bytes.NewReader(data), original), Closer: original}

	if int64(len(data)) > max {
		data = data[:max]
	}
	return data
}

type replayBody struct {
	io.Reader
	io.Closer
}

type bodyCaptureWriter struct {
	gin.ResponseWriter
	buf       bytes.Buffer
	limit     int
	truncated bool
}

func (w *bodyCaptureWriter) capture(data []byte) {
	if w.limit <= 0 || w.buf.Len() >= w.limit {
		w.truncated = true
		return
	}
	remaining := w.limit - w.buf.Len()
	if remaining > len(data) {
		remaining = len(data)
	}
	_, _ = w.buf.Write(data[:remaining])
	if remaining < len(data) {
		w.truncated = true
	}
}

func (w *bodyCaptureWriter) Write(p []byte) (int, error) {
	w.capture(p)
	return w.ResponseWriter.Write(p)
}

func (w *bodyCaptureWriter) WriteString(s string) (int, error) {
	w.capture([]byte(s))
	return w.ResponseWriter.WriteString(s)
}
