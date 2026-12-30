package scalesim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"math/rand/v2"
	"strconv"
	"strings"
	"time"
)

// clockSlack is how far the time in a reply may be from the scale's clock.
const clockSlack = 300

// Scale is one simulated scale: the identity a real one has (MAC, secret, firmware, host) and the
// transport it uses.
type Scale struct {
	Model    Model
	MAC      string // as the scale sends it, "24:E4:2F:12:34:56"
	Secret   string
	Firmware int    // currentfw
	Host     string // a DNS name or dotted IPv4 address: no scheme, port or path
	// Transport is "http" or "https"; WS-30 and WS-50 can only do http. The port is always 80 or
	// 443 on a real scale; the client dials Addr, which a test points at its own listener.
	Transport string
	Seed      uint64           // seeds the random values (battery level, impedance)
	Clock     func() time.Time // default time.Now; tests inject a FakeClock

	// ExpectCTP asks for the time-zone triplet on WS-30 and WS-50, which only get it when the
	// scale has a time zone; the other models always must have it.
	ExpectCTP bool
	// ExpectRecognition asks for a roster user with a recognition weight and its time.
	ExpectRecognition bool
}

// New returns a scale of the model with the defaults of its stock firmware.
func New(model Model, mac, secret string) (*Scale, error) {
	sp, ok := specs[model]
	if !ok {
		return nil, fmt.Errorf("scalesim: unknown model %q", model)
	}
	s := &Scale{Model: model, MAC: mac, Secret: secret, Firmware: sp.fw, Host: "scale.test", Transport: "http", Clock: time.Now}
	return s, s.Validate()
}

func (s *Scale) spec() spec { return specs[s.Model] }

func (s *Scale) now() time.Time {
	if s.Clock == nil {
		return time.Now()
	}
	return s.Clock()
}

// Validate checks what a real scale could not be given.
func (s *Scale) Validate() error {
	sp, ok := specs[s.Model]
	switch {
	case !ok:
		return fmt.Errorf("scalesim: unknown model %q", s.Model)
	case !validMAC(s.MAC):
		return fmt.Errorf("scalesim: MAC %q is not XX:XX:XX:XX:XX:XX", s.MAC)
	case s.Secret == "":
		return errors.New("scalesim: empty secret")
	case s.Transport != "http" && s.Transport != "https":
		return fmt.Errorf("scalesim: transport %q is not http or https", s.Transport)
	case s.Transport == "https" && sp.httpOnly:
		return fmt.Errorf("scalesim: %s can only use http", s.Model)
	case !validHost(s.Host, sp.hostMax):
		return fmt.Errorf("scalesim: host %q is not a DNS name or IPv4 address of at most %d bytes", s.Host, sp.hostMax)
	}
	return nil
}

func validMAC(m string) bool {
	if len(m) != 17 {
		return false
	}
	for i := 0; i < len(m); i++ {
		c := m[i]
		if i%3 == 2 {
			if c != ':' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

func validHost(h string, max int) bool {
	if h == "" || len(h) > max {
		return false
	}
	for i := 0; i < len(h); i++ {
		c := h[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

// NewClient returns the firmware-like client for this scale: its transport, its Host header, one
// connection per request on WS-30 and WS-50 (which always send Connection: close). o carries the
// behaviour options; its Addr must be set.
func (s *Scale) NewClient(addr string, o ClientOptions) (*Client, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	o.Addr, o.Scheme, o.Host = addr, s.Transport, s.Host
	o.CloseEach = o.CloseEach || s.spec().httpOnly
	return NewClient(o), nil
}

// query is what the WBS13 appends to every request.
func (s *Scale) query() string {
	if !s.spec().query {
		return ""
	}
	return "appliver=" + strconv.Itoa(s.spec().stock) + "&appname=" + string(s.Model) + "&apppfm=device"
}

// RosterUser is one user of the list the server sends at login (sp.users).
type RosterUser struct {
	ID  int     `json:"id"`
	SN  string  `json:"sn"`
	FN  string  `json:"fn"`
	Ht  float64 `json:"ht"`
	Agt float64 `json:"agt"`
	Sx  int     `json:"sx"`
	Wt  float64 `json:"wt"`
	Fm  int     `json:"fm"`
	Cr  int64   `json:"cr"`
	Att int     `json:"att"`
	Cs  string  `json:"cs"`
}

// CTP is the time-zone triplet of a session reply.
type CTP struct {
	Goff  int64 `json:"goff"`
	Dst   int64 `json:"dst"`
	Ngoff int64 `json:"ngoff"`
}

// Call is one request and what the server answered.
type Call struct {
	Path   string `json:"path"`
	Action string `json:"action"`
	HTTP   int    `json:"http"`
	Status int    `json:"status"`
}

// Upload is one /measure request.
type Upload struct {
	Users     []int   `json:"users"`
	WeightKg  float64 `json:"weightKg"`
	MeasTime  int64   `json:"measTime"`
	Impedance bool    `json:"impedance,omitempty"`
	Resend    bool    `json:"resend,omitempty"`
	HTTP      int     `json:"http"`
	Status    int     `json:"status"`
}

// Result is what a run found. Problems lists every way a reply did not fit the protocol; an
// error returned beside it means the run could not go on (a dead connection, a bad scenario).
type Result struct {
	Model     Model              `json:"model"`
	SessionID string             `json:"sessionid,omitempty"`
	UTC       int64              `json:"utc,omitempty"`
	CTP       *CTP               `json:"ctp,omitempty"`
	Ind       map[string]float64 `json:"ind,omitempty"`
	Roster    []RosterUser       `json:"roster,omitempty"`
	Logins    int                `json:"logins"`
	Drops     int                `json:"drops"`
	Calls     []Call             `json:"calls"`
	Uploads   []Upload           `json:"uploads"`
	Problems  []string           `json:"problems,omitempty"`
}

// Err is nil when the run found no problem.
func (r *Result) Err() error {
	if len(r.Problems) == 0 {
		return nil
	}
	return errors.New(strings.Join(r.Problems, "; "))
}

// Session plays the model's call order once: login, one weigh-in without a userid, the rest of
// the calls and the end of the session.
func (s *Scale) Session(ctx context.Context, c *Client) (*Result, error) {
	return s.Run(ctx, c, DefaultScenario())
}

// run is the state of one scenario.
type run struct {
	ctx  context.Context
	s    *Scale
	c    *Client
	sp   spec
	rng  *rand.Rand
	res  *Result
	sid  string
	open bool
	last []pair
	up   Upload
	err  error
}

// Run plays a scenario: the steps in order, then the calls the model makes at the end of a
// session (unless the session was dropped).
func (s *Scale) Run(ctx context.Context, c *Client, sc Scenario) (*Result, error) {
	if err := s.Validate(); err != nil {
		return nil, err
	}
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	if c.opts.Scheme == "https" && s.spec().httpOnly {
		return nil, fmt.Errorf("scalesim: %s can only use http", s.Model)
	}
	r := &run{ctx: ctx, s: s, c: c, sp: s.spec(), rng: rand.New(rand.NewPCG(s.Seed, 0x9e3779b97f4a7c15)), res: &Result{Model: s.Model}}
	for i, st := range sc.Steps {
		switch st.Kind {
		case StepLogin:
			r.login(st)
		case StepUpload:
			r.upload(st, false)
		case StepBadClock:
			r.upload(st, true)
		case StepResend:
			r.resend(st)
		case StepDrop:
			r.drop()
		case StepUnknown:
			r.unknown(st)
		}
		if r.err != nil {
			return r.res, fmt.Errorf("scalesim: step %d (%s): %w", i+1, st.Kind, r.err)
		}
	}
	r.finish()
	if r.err != nil {
		return r.res, fmt.Errorf("scalesim: end of session: %w", r.err)
	}
	return r.res, nil
}

func (r *run) problem(format string, a ...any) {
	if len(r.res.Problems) < 50 {
		r.res.Problems = append(r.res.Problems, fmt.Sprintf(format, a...))
	}
}

type reply struct {
	http, status int
	body         json.RawMessage
	ok           bool // the status codes are the ones wanted
}

// call sends one request and checks the envelope, the headers and, for the fixed replies, the body.
func (r *run) call(path string, f []pair, want int) reply {
	action := lookup(f, "action")
	resp, err := r.c.Do(r.ctx, path, r.s.query(), formEncode(f))
	if err != nil {
		r.err = err
		return reply{}
	}
	where := path + " " + action
	rp := reply{http: resp.Status}
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		r.problem("%s: Content-Type %q is not application/json", where, ct)
	}
	if r.sp.httpOnly && !strings.EqualFold(resp.Header.Get("Connection"), "close") {
		r.problem("%s: %s must answer Connection: close, got %q", where, r.s.Model, resp.Header.Get("Connection"))
	}
	var env struct {
		Status *int            `json:"status"`
		Body   json.RawMessage `json:"body"`
	}
	if err := json.Unmarshal(resp.Body, &env); err != nil || env.Status == nil {
		r.problem("%s: the reply is not a {status,...} JSON object", where)
		r.res.Calls = append(r.res.Calls, Call{Path: path, Action: action, HTTP: resp.Status})
		return rp
	}
	rp.status, rp.body = *env.Status, env.Body
	r.res.Calls = append(r.res.Calls, Call{Path: path, Action: action, HTTP: resp.Status, Status: rp.status})
	wantStatus := 0
	if want != 200 {
		wantStatus = want
	}
	switch {
	case resp.Status != want:
		r.problem("%s: HTTP %d, wanted %d", where, resp.Status, want)
	case rp.status != wantStatus:
		r.problem("%s: status %d, wanted %d", where, rp.status, wantStatus)
	default:
		rp.ok = true
		if want == 200 {
			if msg := checkBody(path, action, rp.body); msg != "" {
				r.problem("%s: %s", where, msg)
			}
		}
	}
	return rp
}

func isArray(raw json.RawMessage) bool {
	return len(raw) > 0 && raw[0] == '['
}

// checkBody checks the shape of the fixed replies (design section 6.2); "" means it fits.
func checkBody(path, action string, body json.RawMessage) string {
	var obj map[string]json.RawMessage
	arrays := func(keys ...string) string {
		if err := json.Unmarshal(body, &obj); err != nil {
			return "the body is not an object"
		}
		for _, k := range keys {
			if !isArray(obj[k]) {
				return "the body has no array " + k
			}
		}
		return ""
	}
	switch path + " " + action {
	case "/v2/summary getforscale":
		if !isArray(body) {
			return "the body is not an array"
		}
	case "/v2/screen getbydeviceid":
		return arrays("user")
	case "/v2/screen getcontentbydeviceid":
		return arrays("user_screens")
	case "/v2/measure getlastupdate":
		return arrays("devices")
	case "/v2/feature getbydevice":
		return arrays("device_features", "user_features")
	}
	return ""
}

func (r *run) withSession(f ...pair) []pair {
	return append([]pair{f[0], {"sessionid", r.sid}}, f[1:]...)
}

func (r *run) login(st Step) {
	r.res.Logins++
	r.open = false
	once := r.call("/once", []pair{{"action", "get"}}, 200)
	if !once.ok {
		if r.err == nil {
			r.err = errors.New("no one-time code")
		}
		return
	}
	var o struct {
		Once string `json:"once"`
	}
	_ = json.Unmarshal(once.body, &o)
	if !isHex(o.Once, 24) {
		r.problem("/once get: the code %q is not 24 hex digits", o.Once)
	}
	secret := r.s.Secret
	if st.WrongSecret {
		secret += "x"
	}
	f := []pair{{"action", "new"}, {"auth", r.s.MAC}, {"hash", loginHash(r.sp.sha256, r.s.MAC, secret, o.Once)}}
	f = append(f, r.sessionFields()...)
	ses := r.call("/session", f, st.want())
	if !ses.ok || st.want() != 200 {
		return
	}
	r.session(ses.body)
	r.afterLogin()
}

// sessionFields are the device fields of /session new (README of the WBS13, the WS-30 trace).
func (r *run) sessionFields() []pair {
	battery := strconv.Itoa(40 + r.rng.IntN(60))
	if !r.sp.sha256 {
		return []pair{{"mfgid", strconv.Itoa(r.sp.mfgid)}, {"currentfw", strconv.Itoa(r.s.Firmware)},
			{"batterylvl", battery}, {"duration", "300"}, {"zreboot", "1"}, {"trigger", "weather"}, {"enrich", "t"}}
	}
	link := "1"
	if r.s.Transport == "https" {
		link = "2"
	}
	f := []pair{{"hashmethod", "sha256"}, {"mfgid", strconv.Itoa(r.sp.mfgid)}, {"currentfw", strconv.Itoa(r.s.Firmware)},
		{"batterylvl", battery}, {"duration", "600"}, {"wstarget", "1"}, {"enrich", "t"}, {"trademark", "1"},
		{"network", "1"}, {"httpslink", link}, {"trigger", "weather,ds"}, {"withaccids", "1"}, {"feature_mask", "7"}}
	if r.s.Model == WBS08 {
		f = append(f, pair{"redir", "1"})
	}
	return f
}

// session reads and checks the reply of /session new.
func (r *run) session(body json.RawMessage) {
	var ses struct {
		SessionID string             `json:"sessionid"`
		Syp       map[string]int64   `json:"syp"`
		Ctp       map[string]int64   `json:"ctp"`
		Ind       map[string]float64 `json:"ind"`
		Sp        *struct {
			Users []RosterUser `json:"users"`
		} `json:"sp"`
	}
	if err := json.Unmarshal(body, &ses); err != nil {
		r.problem("/session new: the body does not fit: %v", err)
		return
	}
	res := r.res
	res.SessionID, res.Ind = ses.SessionID, ses.Ind
	r.sid, r.open = ses.SessionID, true
	if !isHex(ses.SessionID, 24) {
		r.problem("/session new: sessionid %q is not 24 hex digits", ses.SessionID)
	}
	utc, ok := ses.Syp["utc"]
	res.UTC = utc
	if !ok || math.Abs(float64(utc-r.s.now().Unix())) > clockSlack {
		r.problem("/session new: syp.utc %d is not the time of the scale's clock", utc)
	}
	r.checkCTP(ses.Ctp)
	if !r.sp.httpOnly {
		for _, k := range []string{"stp", "fm", "ws"} {
			if _, ok := ses.Ind[k]; !ok {
				r.problem("/session new: ind.%s is missing", k)
			}
		}
	}
	if ses.Sp == nil {
		if !r.sp.httpOnly {
			r.problem("/session new: sp (the user list) is missing")
		}
		return
	}
	res.Roster = ses.Sp.Users
	r.checkRoster(ses.Sp.Users)
}

func (r *run) checkCTP(m map[string]int64) {
	if m == nil {
		if r.s.ExpectCTP || !r.sp.httpOnly {
			r.problem("/session new: ctp (the time zone) is missing")
		}
		return
	}
	for _, k := range []string{"goff", "dst", "ngoff"} {
		if _, ok := m[k]; !ok {
			r.problem("/session new: ctp.%s is missing", k)
		}
	}
	r.res.CTP = &CTP{Goff: m["goff"], Dst: m["dst"], Ngoff: m["ngoff"]}
}

func (r *run) checkRoster(users []RosterUser) {
	seen := map[int]bool{}
	recognised := false
	for _, u := range users {
		switch {
		case u.ID <= 0 || seen[u.ID]:
			r.problem("/session new: user id %d is not a unique positive number", u.ID)
		case len(u.SN) < 1 || len(u.SN) > 3: // YOW's short names: one to three letters or digits
			r.problem("/session new: user %d: sn %q is not one to three characters", u.ID, u.SN)
		case u.FN == "" || u.Ht < 0.5 || u.Ht > 2.6 || u.Agt <= 0 || (u.Sx != 0 && u.Sx != 1):
			r.problem("/session new: user %d: the name, height, age or sex does not fit", u.ID)
		case (u.Wt > 0) != (u.Cr > 0):
			r.problem("/session new: user %d: the recognition weight %v and its time %d must come together", u.ID, u.Wt, u.Cr)
		}
		seen[u.ID] = true
		recognised = recognised || u.Wt > 0
	}
	if r.s.ExpectRecognition && !recognised {
		r.problem("/session new: no user has a recognition weight")
	}
}

// afterLogin is what the scale asks before it uploads: the event, a summary per user, the weather.
func (r *run) afterLogin() {
	if r.sp.event {
		data := `{"fw":` + strconv.Itoa(r.s.Firmware) + `}`
		r.call("/v2/event", r.withSession(pair{"action", "fire"}, pair{"type", "116"},
			pair{"epoch", strconv.FormatInt(r.s.now().Unix(), 10)}, pair{"data", data}), 200)
	}
	if len(r.res.Roster) == 0 {
		r.call("/v2/summary", r.withSession(pair{"action", "getforscale"}), 200)
	}
	for _, u := range r.res.Roster {
		r.call("/v2/summary", r.withSession(pair{"action", "getforscale"}, pair{"userid", strconv.Itoa(u.ID)}), 200)
	}
	if r.sp.weather {
		r.call("/v2/weather", r.withSession(pair{"action", "getforecast"}), 200)
	}
}

// impedance is the extra values of a WBS13 weigh-in: types 177, 178 and 189, the phases 201 to
// 203 and the status 207 (what each one means is not documented; the values are random).
func (r *run) impedance() []measure {
	var ms []measure
	for _, t := range []int{177, 178, 189} {
		ms = append(ms, measure{typ: t, value: 300 + r.rng.IntN(400), position: 6})
	}
	for _, t := range []int{201, 202, 203} {
		ms = append(ms, measure{typ: t, value: 1 + r.rng.IntN(40), position: 6})
	}
	return append(ms, measure{typ: 207, position: 6})
}

// syntheticWBS08Measures adds 82 values to the weight. Neither the chosen types and
// positions nor their values are a captured WBS08 weigh-in or a claim about its output.
func syntheticWBS08Measures() []measure {
	var ms []measure
	for _, typ := range []int{176, 177, 178, 189, 200, 201, 202, 203} {
		for _, position := range []int{2, 3, 6, 8, 10, 11, 12} {
			ms = append(ms, measure{typ: typ, value: 1, position: position})
		}
	}
	for _, typ := range []int{173, 174, 175} {
		for _, position := range []int{2, 3, 10, 11, 12} {
			ms = append(ms, measure{typ: typ, value: 1, position: position})
		}
	}
	for _, typ := range []int{5, 6, 8, 11, 76, 77, 88, 158, 159, 168, 169} {
		ms = append(ms, measure{typ: typ, value: 1})
	}
	return ms
}

func (r *run) upload(st Step, badClock bool) {
	if !r.open {
		r.err = errors.New("upload before a successful login")
		return
	}
	if st.Impedance && r.s.Model != WBS13 && r.s.Model != WBS08 {
		r.err = fmt.Errorf("%s sends no impedance", r.s.Model)
		return
	}
	users := append([]int(nil), st.Users...)
	if st.User > 0 {
		users = append(users, st.User)
	}
	if st.RosterUser {
		if len(r.res.Roster) == 0 {
			r.err = errors.New("the server sent no roster user")
			return
		}
		users = append(users, r.res.Roster[0].ID)
	}
	kg := st.WeightKg
	if kg == 0 {
		kg = 73.25
	}
	meastime := r.s.now().Unix()
	if badClock {
		meastime = 946684800 - 86400
	}
	ms := []measure{{typ: 1, value: int(math.Round(kg * 1000)), unit: -3}}
	if r.s.Model == WBS08 {
		ms = append(ms, syntheticWBS08Measures()...)
	} else if st.Impedance {
		ms = append(ms, r.impedance()...)
	}
	f := []pair{{"action", "batchstore"}, {"sessionid", r.sid}, {"macaddress", r.s.MAC}}
	for _, u := range users {
		f = append(f, pair{"userid", strconv.Itoa(u)})
	}
	f = append(f, pair{"devtype", "1"}, pair{"category", "1"}, pair{"attribstatus", "0"},
		pair{"measuregrps", groupsJSON([]group{{meastime: meastime, measures: ms}})})
	r.last = f
	r.up = Upload{Users: users, WeightKg: kg, MeasTime: meastime, Impedance: st.Impedance}
	r.sendUpload(f, r.up, st.want())
}

func (r *run) resend(st Step) {
	if r.last == nil {
		r.err = errors.New("nothing to resend")
		return
	}
	f := append([]pair(nil), r.last...)
	f[1].v = r.sid
	up := r.up
	up.Resend = true
	r.sendUpload(f, up, st.want())
}

func (r *run) sendUpload(f []pair, up Upload, want int) {
	rp := r.call("/measure", f, want)
	up.HTTP, up.Status = rp.http, rp.status
	r.res.Uploads = append(r.res.Uploads, up)
	if rp.ok && want == 200 && r.sp.httpOnly {
		r.checkAck(rp.body)
	}
}

// checkAck checks the acknowledgement of WS-30 and WS-50: [{"updatetime":<now>,"measuregrps":[]}].
func (r *run) checkAck(body json.RawMessage) {
	var ack []struct {
		Updatetime int64             `json:"updatetime"`
		Groups     []json.RawMessage `json:"measuregrps"`
	}
	if err := json.Unmarshal(body, &ack); err != nil || len(ack) != 1 || ack[0].Groups == nil || len(ack[0].Groups) != 0 ||
		math.Abs(float64(ack[0].Updatetime-r.s.now().Unix())) > clockSlack {
		r.problem("/measure batchstore: the acknowledgement of %s is not [{updatetime, measuregrps:[]}]", r.s.Model)
	}
}

func (r *run) unknown(st Step) {
	if !r.open {
		r.err = errors.New("unknown path before a successful login")
		return
	}
	path, action := st.Path, st.Action
	if path == "" {
		path = "/v2/unknown"
	}
	if action == "" {
		action = "future"
	}
	rp, err := r.c.Do(r.ctx, path, r.s.query(), formEncode([]pair{{"action", action}, {"sessionid", r.sid}, {"appname", string(r.s.Model)}}))
	if err != nil {
		r.err = err
		return
	}
	r.res.Calls = append(r.res.Calls, Call{Path: path, Action: action, HTTP: rp.Status})
	if rp.Status != st.want() {
		r.problem("%s %s: HTTP %d, wanted %d", path, action, rp.Status, st.want())
	}
}

func (r *run) drop() {
	_ = r.c.Close()
	r.open = false
	r.res.Drops++
}

// finish plays the calls that follow the upload, and ends the session.
func (r *run) finish() {
	if !r.open {
		return
	}
	if r.sp.full {
		r.call("/v2/measure", r.withSession(pair{"action", "getlastupdate"}, pair{"objects", "devices"}), 200)
		r.call("/v2/screen", r.withSession(pair{"action", "getbydeviceid"}), 200)
		if r.sp.content {
			r.call("/v2/screen", r.withSession(pair{"action", "getcontentbydeviceid"}), 200)
		}
		r.call("/v2/feature", r.withSession(pair{"action", "getbydevice"}), 200)
	}
	r.call("/session", r.withSession(pair{"action", "delete"}), 200)
	r.open = false
}
