package helper

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
)

// requestDumpMu serialises directory creation so a burst of concurrent requests
// cannot interleave MkdirAll calls on a directory that does not exist yet.
var requestDumpMu sync.Mutex

// RequestDumpRecord is the on-disk shape of one archived exchange. Field names
// are stable: downstream tooling greps them, so renaming one is a breaking
// change.
type RequestDumpRecord struct {
	RequestID   string `json:"request_id"`
	DumpedAt    string `json:"dumped_at"`
	Model       string `json:"model"`
	ChannelId   int    `json:"channel_id"`
	ChannelType int    `json:"channel_type"`
	Group       string `json:"group"`
	Username    string `json:"username"`
	TokenName   string `json:"token_name"`
	// ClientStream is what the caller asked for; UpstreamStream is what the
	// gateway actually sent. The two differ exactly when the force-stream
	// rewrite fired, which is the case operators most often want to rebuild.
	ClientStream   bool `json:"client_stream"`
	UpstreamStream bool `json:"upstream_stream"`

	// StartedAt/FinishedAt/DurationMs answer "how slow was this request" without
	// cross-referencing the usage log, which only keeps whole seconds and is
	// pruned on its own schedule.
	StartedAt  string `json:"started_at,omitempty"`
	FinishedAt string `json:"finished_at,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`

	Request  RequestDumpBody  `json:"request"`
	Response *RequestDumpBody `json:"response,omitempty"`
	Usage    json.RawMessage  `json:"usage,omitempty"`
}

// RequestDumpBody holds one side of the exchange.
type RequestDumpBody struct {
	// Bytes is the stored length after any truncation.
	Bytes int `json:"bytes"`
	// Truncated is true when the configured ceiling cut the body.
	Truncated bool `json:"truncated"`
	// JSON is present when the body parsed as a JSON document.
	JSON any `json:"json,omitempty"`
	// Base64 is present only for bodies that are not JSON (multipart uploads,
	// binary payloads), so nothing is lost and nothing bloats the file either.
	Base64 string `json:"base64,omitempty"`
}

// RequestDumpWants reports whether this request should be archived. Callers
// evaluate it per request; the answer does not change between the request and
// the response half, so the two always agree on targeting.
func RequestDumpWants(info *relaycommon.RelayInfo) bool {
	if info == nil {
		return false
	}
	settings := system_setting.GetRequestDumpSettings()
	if settings == nil || !settings.Enabled {
		return false
	}
	if len(settings.Channels) > 0 && !channelExcluded(settings.Channels, info.ChannelId) {
		return false
	}
	if len(settings.Groups) > 0 && !stringListContains(settings.Groups, requestDumpGroup(info)) {
		return false
	}
	return true
}

// requestDumpGroup resolves the billing group the request is charged to.
func requestDumpGroup(info *relaycommon.RelayInfo) string {
	if info == nil {
		return ""
	}
	if info.UsingGroup != "" {
		return info.UsingGroup
	}
	return info.UserGroup
}

func stringListContains(values []string, target string) bool {
	if target == "" {
		return false
	}
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), target) {
			return true
		}
	}
	return false
}

// DumpRequest archives the outbound request body. Failures are logged at debug
// level and never fail the relay: the archive is diagnostics, not a dependency.
func DumpRequest(c *gin.Context, info *relaycommon.RelayInfo, body []byte) {
	if !RequestDumpWants(info) {
		return
	}
	settings := system_setting.GetRequestDumpSettings()
	record := RequestDumpRecord{
		RequestID:      requestDumpRequestID(c),
		DumpedAt:       time.Now().Format(time.RFC3339),
		Model:          info.OriginModelName,
		ChannelId:      info.ChannelId,
		ChannelType:    info.ChannelType,
		Group:          requestDumpGroup(info),
		Username:       requestDumpContextString(c, "username"),
		TokenName:      requestDumpContextString(c, "token_name"),
		ClientStream:   info.ClientStreamRequested,
		UpstreamStream: info.IsStream,
		StartedAt:      formatDumpTime(info.StartTime),
		Request:        newRequestDumpBody(body, settings.RequestDumpEffectiveMaxBodyBytes()),
	}
	if err := writeRequestDump(settings, record); err != nil {
		common.SysLog(common.LogText("request dump (request) skipped: %v", err))
	}
}

// DumpResponse completes the record started by DumpRequest with the answer and
// the billed usage. It rewrites the same file, so the archive costs one write
// for the request and one for the answer.
func DumpResponse(c *gin.Context, info *relaycommon.RelayInfo, body []byte, usage any, upstreamStream bool) {
	if !RequestDumpWants(info) {
		return
	}
	settings := system_setting.GetRequestDumpSettings()
	encoded := newRequestDumpBody(body, settings.RequestDumpEffectiveMaxBodyBytes())
	record := RequestDumpRecord{
		RequestID:      requestDumpRequestID(c),
		DumpedAt:       time.Now().Format(time.RFC3339),
		Model:          info.OriginModelName,
		ChannelId:      info.ChannelId,
		ChannelType:    info.ChannelType,
		Group:          requestDumpGroup(info),
		Username:       requestDumpContextString(c, "username"),
		TokenName:      requestDumpContextString(c, "token_name"),
		ClientStream:   info.ClientStreamRequested,
		UpstreamStream: upstreamStream,
		StartedAt:      formatDumpTime(info.StartTime),
		FinishedAt:     time.Now().Format(time.RFC3339Nano),
		DurationMs:     dumpDurationMs(info),
		Response:       &encoded,
	}
	if settings.IncludeUsage && usage != nil {
		if marshalled, err := common.Marshal(usage); err == nil {
			record.Usage = marshalled
		}
	}
	if err := writeRequestDump(settings, record); err != nil {
		common.SysLog(common.LogText("request dump (response) skipped: %v", err))
	}
}

// formatDumpTime renders a timestamp for the archive, keeping sub-second
// precision so two requests in the same second stay distinguishable.
func formatDumpTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Format(time.RFC3339Nano)
}

// dumpDurationMs reports the wall time from the request start to the moment the
// answer was written. It reads the same start time the relay uses, so the figure
// matches what the operator sees elsewhere.
func dumpDurationMs(info *relaycommon.RelayInfo) int64 {
	if info == nil || info.StartTime.IsZero() {
		return 0
	}
	return time.Since(info.StartTime).Milliseconds()
}

func requestDumpRequestID(c *gin.Context) string {
	if c == nil {
		return ""
	}
	if id := c.GetString(common.RequestIdKey); id != "" {
		return id
	}
	return c.GetHeader(common.RequestIdKey)
}

func requestDumpContextString(c *gin.Context, key string) string {
	if c == nil {
		return ""
	}
	return c.GetString(key)
}

func newRequestDumpBody(body []byte, limit int) RequestDumpBody {
	out := RequestDumpBody{}
	if limit > 0 && len(body) > limit {
		body = body[:limit]
		out.Truncated = true
	}
	out.Bytes = len(body)
	if len(body) == 0 {
		return out
	}
	var parsed any
	if err := json.Unmarshal(body, &parsed); err == nil {
		out.JSON = parsed
		return out
	}
	out.Base64 = base64.StdEncoding.EncodeToString(body)
	return out
}

// writeRequestDump writes the record to a file named after the request id, so an
// operator holding a log line can jump straight to the file.
func writeRequestDump(settings *system_setting.RequestDumpSettings, record RequestDumpRecord) error {
	dir := settings.RequestDumpEffectiveDirectory()
	requestDumpMu.Lock()
	// The archive holds prompts, completions, usernames and token names. On a
	// shared host the 0o755/0o644 pair let every local user read them, so the
	// directory is private and so is each record.
	err := os.MkdirAll(dir, 0o700)
	requestDumpMu.Unlock()
	if err != nil {
		return err
	}
	name := record.RequestID
	if name == "" {
		name = uuid.NewString()
	}
	path := filepath.Join(dir, sanitizeRequestDumpName(name)+".json")

	// The request half is written before the relay runs and the response half
	// after it, so the second write merges into the first instead of replacing
	// it. Without this the archive holds an answer with no prompt, which is the
	// one thing an operator needs when reading a call back.
	record = mergeRequestDump(path, record)
	encoded, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return err
	}
	// Write to a temporary file and rename: a reader tailing the directory never
	// sees a half-written record, and a crash cannot leave a corrupt one behind.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, encoded, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

func sanitizeRequestDumpName(name string) string {
	var builder strings.Builder
	builder.Grow(len(name))
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			builder.WriteRune(r)
		default:
			builder.WriteByte('_')
		}
	}
	out := builder.String()
	if len(out) > 180 {
		out = out[:180]
	}
	if out == "" || out == "." || out == ".." {
		return uuid.NewString()
	}
	return out
}

// mergeRequestDump folds a fresh half into whatever is already on disk for the
// same request id: bodies stay with whichever write carried them, and the
// response-half fields win because they are the later, more complete ones.
func mergeRequestDump(path string, incoming RequestDumpRecord) RequestDumpRecord {
	existing, err := os.ReadFile(path)
	if err != nil {
		return incoming
	}
	var previous RequestDumpRecord
	if err := json.Unmarshal(existing, &previous); err != nil {
		return incoming
	}
	merged := incoming
	if isEmptyRequestDumpBody(merged.Request) && !isEmptyRequestDumpBody(previous.Request) {
		merged.Request = previous.Request
	}
	if isEmptyRequestDumpBody(derefRequestDumpBody(merged.Response)) && !isEmptyRequestDumpBody(derefRequestDumpBody(previous.Response)) {
		merged.Response = previous.Response
	}
	if len(merged.Usage) == 0 && len(previous.Usage) > 0 {
		merged.Usage = previous.Usage
	}
	// The response half learns whether the gateway really streamed upstream; the
	// request half only knows the intent.
	merged.UpstreamStream = incoming.UpstreamStream || previous.UpstreamStream
	return merged
}

func isEmptyRequestDumpBody(body RequestDumpBody) bool {
	return body.Bytes == 0 && body.JSON == nil && body.Base64 == ""
}

func derefRequestDumpBody(body *RequestDumpBody) RequestDumpBody {
	if body == nil {
		return RequestDumpBody{}
	}
	return *body
}

// PeekResponseBody reads the response body, restores it for the adaptor, and
// returns a copy for the archive. Only called when an archive is being written,
// because the copy costs the size of one response.
func PeekResponseBody(resp *http.Response) []byte {
	if resp == nil || resp.Body == nil {
		return nil
	}
	data, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil
	}
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(data))
	return data
}

// PeekResponseBodyForDump copies the response body for the archive, or returns
// nil when no archive is being written. It keeps the body readable for the
// adaptor, so it is safe on any response path.
func PeekResponseBodyForDump(resp *http.Response, info *relaycommon.RelayInfo) []byte {
	if !RequestDumpWants(info) {
		return nil
	}
	return PeekResponseBody(resp)
}
