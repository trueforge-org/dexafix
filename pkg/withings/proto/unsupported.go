package scaleproto

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Bounds for an observed unsupported request. Nothing a scale (or a scanner) sends is trusted:
// every string, slice and count is capped and the serialized record stays within a small budget.
const (
	maxObservedPathLen  = 256
	maxObservedAction   = 64
	maxObservedMethod   = 16
	maxObservedName     = 64
	maxObservedValue    = 64
	maxObservedValues   = 4
	maxObservedFields   = 64
	maxObservedCount    = 1024
	maxObservedJSONDeep = 6
	maxObservedJSONNode = 64
	maxObservedDetail   = 4096
	maxDecodeBytes      = 16 * 1024
	maxObservedTrans    = 16
)

// The reasons an observed request is not implemented. An implemented route and action makes
// Observe return ok=false.
const (
	reasonUnsupportedAction = "unsupported-action"
	reasonWrongMethod       = "wrong-method"
	reasonUnknownPath       = "unknown-path"
	reasonBodyTooLarge      = "body-too-large"
)

var errUnsupportedTooLarge = errors.New("unsupported request too large")

// UnsupportedRequest is a sanitized description of a scale request the server does not implement.
// It holds no raw query, body, values of sensitive or unknown fields, or session id.
type UnsupportedRequest struct {
	Method    string          `json:"method"`
	Path      string          `json:"path"`
	Action    string          `json:"action"`
	Endpoint  string          `json:"endpoint"`
	Reason    string          `json:"reason"`
	Status    int             `json:"status"`
	Transport string          `json:"transport"`
	Size      int             `json:"size"`
	Truncated bool            `json:"truncated"`
	Malformed bool            `json:"malformed"`
	Query     []ObservedField `json:"query"`
	Form      []ObservedField `json:"form"`
	JSON      []ObservedJSON  `json:"json"`
	Claims    Claims          `json:"claims"`
}

// ObservedField is one query or form key, with its occurrence count and bounded values for the
// allow-listed protocol metadata keys only.
type ObservedField struct {
	Name     string   `json:"name"`
	Kind     string   `json:"kind"`
	Count    int      `json:"count"`
	Values   []string `json:"values"`
	Redacted bool     `json:"redacted"`
}

// ObservedJSON is one JSON value: its name, type, array count, bounded child fields and, for the
// allow-listed metadata scalar names, its value. Array samples keep the first element only.
type ObservedJSON struct {
	Name     string         `json:"name"`
	Kind     string         `json:"kind"`
	Count    int            `json:"count"`
	Fields   []ObservedJSON `json:"fields"`
	Values   []string       `json:"values"`
	Redacted bool           `json:"redacted"`
}

// Claims are what a scale says about itself. They are claims only and never trusted for identity.
type Claims struct {
	Model    string `json:"model"`
	Firmware string `json:"firmware"`
}

// Allow-listed form/query keys whose bounded scalar values may be kept.
var observedFormKeys = map[string]bool{
	"action": true, "appname": true, "applver": true, "apppfm": true, "mfgid": true,
	"currentfw": true, "batterylvl": true, "hashmethod": true, "devtype": true,
	"category": true, "type": true, "epoch": true, "unit": true, "position": true,
	"feature_mask": true, "httpslink": true, "withaccids": true, "trigger": true,
	"enrich": true, "trademark": true, "network": true, "duration": true,
	"wstarget": true, "zreboot": true,
}

// Keys whose values are never retained, even if they would otherwise be allowed.
var observedSensitiveKeys = map[string]bool{
	"sessionid": true, "auth": true, "hash": true, "secret": true, "mac": true,
	"macaddress": true, "password": true, "token": true, "email": true, "name": true,
	"userid": true, "measuregrps": true, "data": true,
}

// Form keys known to carry JSON.
var observedJSONFormKeys = map[string]bool{
	"measuregrps": true, "data": true, "sp": true, "users": true, "screen": true, "summary": true,
}

// JSON scalar keys whose bounded values may be kept.
var observedJSONKeys = map[string]bool{
	"type": true, "unit": true, "position": true, "algo": true,
}

// Cheap markers that show a POST to an unknown path came from a scale.
var observedScaleMarkers = []string{
	"action", "sessionid", "macaddress", "mfgid", "currentfw", "appname", "applver", "apppfm", "hashmethod",
}

// Observe classifies a scale request and, when it is not implemented, returns a bounded sanitized
// description. ok is false for any implemented route and action (Route, ParseForm and Dispatch).
// The raw sessionid value is returned separately so the caller can send it for verification without
// storing or logging it; it never appears in the returned struct.
func Observe(method, path, rawQuery string, body []byte, contentType string, status int, secure bool) (UnsupportedRequest, string, bool) {
	originalSize := len(body)
	bodyTooLarge := originalSize > MaxBody
	queryTruncated := len(rawQuery) > MaxBody
	if bodyTooLarge {
		body = body[:MaxBody]
	}
	if queryTruncated {
		rawQuery = rawQuery[:MaxBody]
	}

	queryForm, _ := ParseForm(rawQuery, nil)
	directJSON := isJSONContentType(contentType)
	var bodyForm Form
	var merged Form
	if directJSON {
		merged = queryForm
	} else {
		bodyForm, _ = ParseForm("", body)
		merged, _ = ParseForm(rawQuery, body)
	}

	endpoint, knownPath := "", false
	if len(path) <= maxObservedPathLen {
		endpoint, knownPath = routes[path]
	}
	var reason string
	switch {
	case knownPath && method != "POST":
		reason = reasonWrongMethod
	case knownPath && bodyTooLarge:
		reason = reasonBodyTooLarge
	case knownPath:
		if _, ok := Dispatch(endpoint, merged); ok && queryActionImplemented(endpoint, merged) {
			return UnsupportedRequest{}, "", false
		}
		reason = reasonUnsupportedAction
	case method == "POST" && (strings.HasPrefix(path, "/v2/") || strings.HasPrefix(path, "/cgi-bin/") || hasScaleMarker(merged)):
		if bodyTooLarge {
			reason = reasonBodyTooLarge
		} else {
			reason = reasonUnknownPath
		}
	default:
		return UnsupportedRequest{}, "", false
	}

	truncated := bodyTooLarge || queryTruncated
	u := UnsupportedRequest{
		Method:    method,
		Path:      path,
		Action:    merged.Get("action"),
		Endpoint:  endpoint,
		Reason:    reason,
		Status:    status,
		Transport: transportName(secure),
		Size:      originalSize,
		Truncated: truncated,
		Claims: Claims{
			Model:    firstNonEmptyForm(merged, "appname", "model"),
			Firmware: firstNonEmptyForm(merged, "currentfw", "firmware"),
		},
	}
	u.Query = fieldsFromForm(queryForm, &truncated)
	u.Form = fieldsFromForm(bodyForm, &truncated)

	walk := &jsonWalk{}
	var directValue any
	if directJSON && !isEmptyJSON(body) {
		v, malformed := decodeJSON(body)
		if malformed {
			u.Malformed = true
		} else {
			directValue = v
			if node, ok := walk.node("", v, 1); ok {
				u.JSON = append(u.JSON, node)
			}
		}
	}
formJSON:
	for _, key := range merged.Keys() {
		if !observedJSONFormKeys[strings.ToLower(key)] {
			continue
		}
		for _, raw := range merged.GetAll(key) {
			if isEmptyJSON([]byte(raw)) {
				continue
			}
			if walk.nodes >= maxObservedJSONNode {
				walk.truncated = true
				break formJSON
			}
			v, malformed := decodeJSON([]byte(raw))
			if malformed {
				u.Malformed = true
				continue
			}
			if node, ok := walk.node(key, v, 1); ok {
				u.JSON = append(u.JSON, node)
			}
		}
	}
	if walk.truncated {
		u.Truncated = true
	}
	if u.Claims.Model == "" {
		u.Claims.Model = firstNonEmptyJSON(directValue, "appname", "model")
	}
	if u.Claims.Firmware == "" {
		u.Claims.Firmware = firstNonEmptyJSON(directValue, "currentfw", "firmware")
	}

	sessionID := merged.Get("sessionid")
	if sessionID == "" {
		sessionID = firstNonEmptyJSON(directValue, "sessionid")
	}
	if len(sessionID) > 256 { // longer than VerifySession accepts, so it cannot identify a session
		sessionID = ""
	}
	return sanitizeUnsupported(u), sessionID, true
}

// queryActionImplemented mirrors the action check of QueryReply for the endpoints whose Dispatch
// accepts every action and leaves the check to QueryReply.
func queryActionImplemented(endpoint string, f Form) bool {
	switch endpoint {
	case EndpointUpdate:
		return f.Get("action") == "getlastupdate" && f.Get("objects") == "devices"
	case EndpointFeature:
		return f.Get("action") == "getbydevice"
	}
	return true
}

// EncodeUnsupportedRequest serializes the sanitized record as deterministic JSON for transfer and
// storage. It applies the same bounds and redaction rules as Decode so no unsanitized value leaves.
func EncodeUnsupportedRequest(u UnsupportedRequest) ([]byte, error) {
	return json.Marshal(sanitizeUnsupported(u))
}

// DecodeUnsupportedRequest parses and re-bounds a record from another process. Input over 16 KiB is
// rejected, and every field is clamped and sanitized again so the API trusts nothing from the gateway.
func DecodeUnsupportedRequest(data []byte) (UnsupportedRequest, error) {
	if len(data) > maxDecodeBytes {
		return UnsupportedRequest{}, errUnsupportedTooLarge
	}
	var u UnsupportedRequest
	if err := json.Unmarshal(data, &u); err != nil {
		return UnsupportedRequest{}, err
	}
	return sanitizeUnsupported(u), nil
}

func sanitizeUnsupported(u UnsupportedRequest) UnsupportedRequest {
	truncated := u.Truncated
	clean := func(s string, max int) string {
		out, cut := cleanText(s, max)
		if cut {
			truncated = true
		}
		return out
	}
	u.Method = clean(u.Method, maxObservedMethod)
	u.Path = clean(u.Path, maxObservedPathLen)
	u.Action = clean(u.Action, maxObservedAction)
	u.Endpoint = clean(u.Endpoint, maxObservedName)
	u.Reason = clean(u.Reason, maxObservedName)
	u.Transport = clean(u.Transport, maxObservedTrans)
	u.Claims.Model = clean(u.Claims.Model, maxObservedValue)
	u.Claims.Firmware = clean(u.Claims.Firmware, maxObservedValue)
	if u.Status < 0 || u.Status > 999 {
		u.Status = 0
		truncated = true
	}
	if u.Size < 0 {
		u.Size = 0
		truncated = true
	}
	if u.Size > MaxBody {
		u.Size = MaxBody
		truncated = true
	}

	var cut bool
	u.Query, cut = sanitizeObservedFields(u.Query)
	truncated = truncated || cut
	u.Form, cut = sanitizeObservedFields(u.Form)
	truncated = truncated || cut
	u.JSON, cut = sanitizeObservedJSON(u.JSON)
	truncated = truncated || cut

	for len(u.JSON) > 0 || len(u.Form) > 0 || len(u.Query) > 0 {
		if encoded, _ := json.Marshal(u); len(encoded) <= maxObservedDetail {
			break
		}
		switch {
		case len(u.JSON) > 0:
			u.JSON = trimLastJSON(u.JSON)
		case len(u.Form) > 0:
			u.Form = u.Form[:len(u.Form)-1]
		default:
			u.Query = u.Query[:len(u.Query)-1]
		}
		if len(u.JSON) == 0 {
			u.JSON = nil
		}
		if len(u.Form) == 0 {
			u.Form = nil
		}
		if len(u.Query) == 0 {
			u.Query = nil
		}
		truncated = true
	}
	u.Truncated = truncated
	return u
}

func sanitizeObservedFields(fields []ObservedField) ([]ObservedField, bool) {
	if len(fields) == 0 {
		return nil, false
	}
	truncated := false
	if len(fields) > maxObservedFields {
		fields = fields[:maxObservedFields]
		truncated = true
	}
	var out []ObservedField
	for _, f := range fields {
		name, cut := cleanText(f.Name, maxObservedName)
		truncated = truncated || cut
		kind, cut := cleanText(f.Kind, maxObservedName)
		truncated = truncated || cut
		count, cut := boundCount(f.Count)
		truncated = truncated || cut

		lower := strings.ToLower(name)
		allowed := observedFormKeys[lower] && !observedSensitiveKeys[lower]
		nf := ObservedField{Name: name, Kind: kind, Count: count, Redacted: f.Redacted}
		if allowed {
			for i, v := range f.Values {
				if i >= maxObservedValues {
					truncated = true
					break
				}
				cv, c := cleanText(v, maxObservedValue)
				truncated = truncated || c
				nf.Values = append(nf.Values, cv)
			}
		} else {
			for _, v := range f.Values {
				if v != "" {
					nf.Redacted = true
				}
			}
		}
		out = append(out, nf)
	}
	return out, truncated
}

func sanitizeObservedJSON(nodes []ObservedJSON) ([]ObservedJSON, bool) {
	if len(nodes) == 0 {
		return nil, false
	}
	b := &jsonBound{}
	return b.cleanNodes(nodes, 1), b.truncated
}

type jsonBound struct {
	nodes     int
	truncated bool
}

func (b *jsonBound) cleanNodes(nodes []ObservedJSON, depth int) []ObservedJSON {
	var out []ObservedJSON
	for _, n := range nodes {
		if b.nodes >= maxObservedJSONNode {
			b.truncated = true
			break
		}
		b.nodes++
		out = append(out, b.cleanNode(n, depth))
	}
	return out
}

func (b *jsonBound) cleanNode(n ObservedJSON, depth int) ObservedJSON {
	name, cut := cleanText(n.Name, maxObservedName)
	if cut {
		b.truncated = true
	}
	kind, cut := cleanText(n.Kind, maxObservedName)
	if cut {
		b.truncated = true
	}
	if !validJSONKind(kind) {
		kind = "unknown"
		b.truncated = true
	}
	count, cut := boundCount(n.Count)
	if cut {
		b.truncated = true
	}
	out := ObservedJSON{Name: name, Kind: kind, Count: count, Redacted: n.Redacted}
	b.cleanValues(&out, n.Values)
	if len(n.Fields) > 0 {
		if depth >= maxObservedJSONDeep {
			b.truncated = true
		} else {
			fields := n.Fields
			if kind == "array" && len(fields) > 1 {
				fields = fields[:1]
				b.truncated = true
			}
			out.Fields = b.cleanNodes(fields, depth+1)
		}
	}
	return out
}

func (b *jsonBound) cleanValues(n *ObservedJSON, values []string) {
	switch n.Kind {
	case "string", "number", "bool":
	default:
		if len(values) > 0 {
			for _, v := range values {
				if v != "" {
					n.Redacted = true
				}
			}
			b.truncated = true
		}
		return
	}
	lower := strings.ToLower(n.Name)
	if !observedJSONKeys[lower] || observedSensitiveKeys[lower] {
		for _, v := range values {
			if v != "" {
				n.Redacted = true
			}
		}
		return
	}
	for i, v := range values {
		if i >= maxObservedValues {
			b.truncated = true
			break
		}
		cv, cut := cleanText(v, maxObservedValue)
		if cut {
			b.truncated = true
		}
		n.Values = append(n.Values, cv)
	}
}

func validJSONKind(kind string) bool {
	switch kind {
	case "object", "array", "string", "number", "bool", "null":
		return true
	}
	return false
}

func boundCount(n int) (int, bool) {
	if n < 0 {
		return 0, true
	}
	if n > maxObservedCount {
		return maxObservedCount, true
	}
	return n, false
}

func trimLastJSON(nodes []ObservedJSON) []ObservedJSON {
	last := len(nodes) - 1
	if len(nodes[last].Fields) > 0 {
		trimmed := trimLastJSON(nodes[last].Fields)
		if len(trimmed) > 0 {
			nodes[last].Fields = trimmed
			return nodes
		}
	}
	return nodes[:last]
}

func fieldsFromForm(f Form, truncated *bool) []ObservedField {
	keys := f.Keys()
	if len(keys) > maxObservedFields {
		keys = keys[:maxObservedFields]
		*truncated = true
	}
	var out []ObservedField
	for _, k := range keys {
		kind := "string"
		if observedJSONFormKeys[strings.ToLower(k)] {
			kind = "json"
		}
		values := f.GetAll(k)
		out = append(out, ObservedField{Name: k, Kind: kind, Count: len(values), Values: values})
	}
	return out
}

func hasScaleMarker(f Form) bool {
	for _, k := range observedScaleMarkers {
		if f.Get(k) != "" {
			return true
		}
	}
	return false
}

func isJSONContentType(contentType string) bool {
	if i := strings.IndexByte(contentType, ';'); i >= 0 {
		contentType = contentType[:i]
	}
	return strings.EqualFold(strings.TrimSpace(contentType), "application/json")
}

func transportName(secure bool) string {
	if secure {
		return "https"
	}
	return "http"
}

func firstNonEmptyForm(f Form, keys ...string) string {
	for _, k := range keys {
		if v := f.Get(k); v != "" {
			return v
		}
	}
	return ""
}

func firstNonEmptyJSON(v any, keys ...string) string {
	obj, ok := v.(map[string]any)
	if !ok {
		return ""
	}
	for _, k := range keys {
		if s, ok := obj[k].(string); ok && s != "" {
			return s
		}
	}
	return ""
}

func isEmptyJSON(body []byte) bool {
	return len(bytes.TrimSpace(body)) == 0
}

func decodeJSON(body []byte) (any, bool) {
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, true
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, true
	}
	return v, false
}

type jsonWalk struct {
	nodes     int
	truncated bool
}

func (w *jsonWalk) node(name string, v any, depth int) (ObservedJSON, bool) {
	if w.nodes >= maxObservedJSONNode {
		w.truncated = true
		return ObservedJSON{}, false
	}
	w.nodes++
	n := ObservedJSON{Name: name}
	switch x := v.(type) {
	case map[string]any:
		n.Kind = "object"
		if len(x) > 0 {
			if depth >= maxObservedJSONDeep {
				w.truncated = true
			} else {
				keys := make([]string, 0, len(x))
				for k := range x {
					keys = append(keys, k)
				}
				sort.Strings(keys)
				for _, k := range keys {
					child, ok := w.node(k, x[k], depth+1)
					if !ok {
						break
					}
					n.Fields = append(n.Fields, child)
				}
			}
		}
	case []any:
		n.Kind = "array"
		n.Count = len(x)
		if len(x) > 0 {
			if depth >= maxObservedJSONDeep {
				w.truncated = true
			} else if child, ok := w.node("[]", x[0], depth+1); ok {
				n.Fields = append(n.Fields, child)
			}
		}
	case string:
		n.Kind = "string"
		n.Values = []string{x}
	case json.Number:
		n.Kind = "number"
		n.Values = []string{string(x)}
	case bool:
		n.Kind = "bool"
		if x {
			n.Values = []string{"true"}
		} else {
			n.Values = []string{"false"}
		}
	case nil:
		n.Kind = "null"
	}
	return n, true
}

// cleanText replaces invalid UTF-8, strips control characters and keeps at most max runes. The
// second result is true when a visible rune past max was dropped.
func cleanText(s string, max int) (string, bool) {
	var b strings.Builder
	n := 0
	truncated := false
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		i += size
		if r == utf8.RuneError && size == 1 {
			r = '\uFFFD'
		}
		if unicode.IsControl(r) {
			continue
		}
		if n >= max {
			truncated = true
			break
		}
		b.WriteRune(r)
		n++
	}
	return b.String(), truncated
}
