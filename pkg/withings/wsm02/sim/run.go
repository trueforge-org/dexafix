package matsim

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
)

type reply struct {
	http, status int
	body         json.RawMessage
	valid        bool
}

type run struct {
	ctx            context.Context
	m              *Mat
	c              *Client
	res            *Result
	sid            string
	userID         int64
	lastActivityID int64
	err            error
}

// Run plays a scenario against the server the client points at. A problem is a reply that does
// not fit the protocol; an error means the run could not go on.
func (m *Mat) Run(ctx context.Context, c *Client, sc Scenario) (*Result, error) {
	if err := m.Validate(); err != nil {
		return nil, err
	}
	if err := sc.Validate(); err != nil {
		return nil, err
	}
	r := &run{ctx: ctx, m: m, c: c, res: &Result{}, userID: m.UserID}
	for i, st := range sc.Steps {
		switch st.Kind {
		case StepProbe:
			r.probe(st)
		case StepLogin:
			r.authedLogin(&st)
		case StepLive:
			r.live(st)
		case StepCSV:
			r.csv(st)
		case StepSummary:
			r.summary(st)
		case StepActivity:
			r.activity(st)
		case StepEvent:
			r.event(st)
		case StepDelete:
			r.deleteSession(st)
		case StepDrop:
			r.drop()
		}
		if r.err != nil {
			return r.res, fmt.Errorf("matsim: step %d (%s): %w", i+1, st.Kind, r.err)
		}
	}
	return r.res, nil
}

func (r *run) problem(format string, a ...any) {
	if len(r.res.Problems) < 50 {
		r.res.Problems = append(r.res.Problems, fmt.Sprintf(format, a...))
	}
}

// send writes one request and reads the envelope of its reply.
func (r *run) send(path, action, form string, chunked bool) (reply, error) {
	resp, err := r.c.do(r.ctx, path, r.m.query(), form, chunked)
	if err != nil {
		return reply{}, err
	}
	r.res.Problems = append(r.res.Problems, resp.Problems...)
	where := path + " " + action
	if resp.Status != 200 {
		r.problem("%s: HTTP %d, wanted 200", where, resp.Status)
	}
	var env struct {
		Status *int            `json:"status"`
		Body   json.RawMessage `json:"body"`
	}
	rp := reply{http: resp.Status, status: -1}
	if err := json.Unmarshal(resp.Body, &env); err != nil || env.Status == nil {
		r.problem("%s: the reply is not a {status,...} JSON object", where)
		r.res.Calls = append(r.res.Calls, Call{Path: path, Action: action, HTTP: resp.Status, Status: -1})
		return rp, nil
	}
	rp.status, rp.body, rp.valid = *env.Status, env.Body, true
	r.res.Calls = append(r.res.Calls, Call{Path: path, Action: action, HTTP: resp.Status, Status: rp.status})
	return rp, nil
}

// authed sends a request that names the session, logging in again once when the server answers
// 2555, as the firmware does.
func (r *run) authed(path, action string, chunked bool, rest ...pair) (reply, error) {
	for attempt := 0; ; attempt++ {
		if r.sid == "" {
			return reply{}, errors.New("request before a successful login")
		}
		pairs := append([]pair{{"action", action}, {"sessionid", r.sid}}, rest...)
		rp, err := r.send(path, action, formEncode(pairs), chunked)
		if err != nil {
			return rp, err
		}
		if rp.valid && rp.status == StatusLoginAgain {
			if attempt == 0 {
				r.res.Relogins++
				if err := r.doLogin(false, false); err != nil {
					return rp, err
				}
				if r.sid == "" {
					return rp, errors.New("no session after logging in again")
				}
				continue
			}
			r.problem("%s %s: still status 2555 after logging in again", path, action)
		}
		return rp, nil
	}
}

func (r *run) authedLogin(st *Step) {
	r.err = r.doLogin(st.WrongSecret, st.Chunked)
}

func (r *run) doLogin(wrongSecret, chunked bool) error {
	r.sid = ""
	r.res.SessionID = ""
	onceReply, err := r.send("/once", "get", formEncode([]pair{{"action", "get"}}), chunked)
	if err != nil {
		return err
	}
	if !onceReply.valid || onceReply.status != 0 {
		if onceReply.valid {
			r.problem("/once get: status %d, wanted 0", onceReply.status)
		}
		return errors.New("no one-time code")
	}
	var once struct {
		Once string `json:"once"`
	}
	if err := json.Unmarshal(onceReply.body, &once); err != nil || once.Once == "" || len(once.Once) > 31 {
		r.problem("/once get: the code is not 1 to 31 characters")
		return errors.New("no one-time code")
	}
	secret := r.m.Secret
	if wrongSecret {
		secret += "x"
	}
	fields := []pair{
		{"action", "new"}, {"auth", r.m.MAC}, {"hash", loginHash(r.m.MAC, secret, once.Once)},
		{"mfgid", itoa(r.m.MfgID)}, {"currentfw", itoa(int64(r.m.Firmware))}, {"batterylvl", itoa(int64(r.m.Battery))},
		{"duration", "5"}, {"wstarget", "1"}, {"enrich", "t"}, {"trademark", "1"}, {"network", "1"},
		{"httpslink", "2"}, {"hashmethod", "sha256"}, {"withaccids", "1"}, {"redir", "1"},
	}
	r.res.Logins++
	rp, err := r.send("/session", "new", formEncode(fields), chunked)
	if err != nil {
		return err
	}
	if !rp.valid {
		return errors.New("no session")
	}
	if rp.status != 0 {
		if rp.status == StatusLoginAgain && wrongSecret {
			r.sid = ""
			return nil
		}
		if rp.status == StatusLoginAgain {
			r.problem("/session new: login refused with 2555")
		} else {
			r.problem("/session new: status %d, wanted 0", rp.status)
		}
		return nil
	}
	var body struct {
		SessionID *string `json:"sessionid"`
		Syp       *struct {
			UTC  *int64 `json:"utc"`
			BLC  string `json:"blc"`
			SHA1 string `json:"sha1"`
		} `json:"syp"`
		SP *struct {
			Users []struct {
				ID *int64 `json:"id"`
			} `json:"users"`
		} `json:"sp"`
	}
	if err := json.Unmarshal(rp.body, &body); err != nil || body.SessionID == nil {
		r.problem("/session new: the body has no sessionid")
		return errors.New("no session")
	}
	if wrongSecret {
		r.problem("/session new: a wrong secret was accepted")
	}
	if once := *body.SessionID; once == "" || len(once) > 31 {
		r.problem("/session new: sessionid %q is not 1 to 31 characters", once)
		r.sid = ""
		return errors.New("no session")
	}
	r.sid = *body.SessionID
	r.res.SessionID = r.sid
	if body.Syp != nil && body.Syp.UTC != nil {
		r.res.UTC = *body.Syp.UTC
	}
	if body.Syp != nil {
		r.res.BLC, r.res.SHA1 = body.Syp.BLC, body.Syp.SHA1
	}
	if body.SP != nil && len(body.SP.Users) > 0 && body.SP.Users[0].ID != nil {
		r.userID = *body.SP.Users[0].ID
	}
	return nil
}

func (r *run) probe(st Step) {
	rp, err := r.send("/once", "probe", formEncode([]pair{{"action", "probe"}}), st.Chunked)
	if err != nil {
		r.err = err
		return
	}
	if rp.valid && rp.status != 0 {
		r.problem("/once probe: status %d, wanted 0", rp.status)
	}
}

func (r *run) live(st Step) {
	rp, err := r.authed("/v2/measure", "storewamhf", st.Chunked,
		pair{"userid", itoa(r.userID)}, pair{"measuregrps", encodeLive(st.Live)})
	if err != nil {
		r.err = err
		return
	}
	if rp.valid && rp.status != 0 {
		r.problem("/v2/measure storewamhf: status %d, wanted 0", rp.status)
	}
}

func (r *run) csv(st Step) {
	rp, err := r.authed("/maint", "store", st.Chunked,
		pair{"source", "1"}, pair{"type", "4"}, pair{"mac", r.m.MAC}, pair{"data", encodeCSV(st.CSV)})
	if err != nil {
		r.err = err
		return
	}
	if rp.valid && rp.status != 0 {
		r.problem("/maint type 4: status %d, wanted 0", rp.status)
	}
}

func (r *run) summary(st Step) {
	rp, err := r.authed("/maint", "store", st.Chunked,
		pair{"source", "1"}, pair{"type", "1"}, pair{"mac", r.m.MAC}, pair{"data", encodeSummary(st.Summary)})
	if err != nil {
		r.err = err
		return
	}
	if rp.valid && rp.status != 0 {
		r.problem("/maint type 1: status %d, wanted 0", rp.status)
	}
}

func (r *run) activity(st Step) {
	a := st.Activity
	action := "store"
	if a.Update {
		action = "update"
	}
	userID := a.UserID
	if userID == 0 {
		userID = r.userID
	}
	rest := []pair{{"model", itoa(int64(a.Model))}, {"subcategory", itoa(int64(a.Subcategory))},
		{"userid", itoa(userID)}, {"completed", itoa(int64(a.Completed))}, {"inprogress", itoa(int64(a.InProgress))},
		{"snoring_enabled", itoa(int64(a.SnoringEnabled))}}
	if a.StartDate != 0 {
		rest = append(rest, pair{"startdate", itoa(a.StartDate)})
	}
	if a.EndDate != 0 {
		rest = append(rest, pair{"enddate", itoa(a.EndDate)})
	}
	if a.Update {
		id := a.ActivityID
		if id == "" {
			if r.lastActivityID == 0 {
				r.err = errors.New("activity update without an activity id")
				return
			}
			id = itoa(r.lastActivityID)
		}
		rest = append(rest, pair{"activityid", id})
	}
	if a.DebugData != "" {
		rest = append(rest, pair{"debug_data", a.DebugData})
	}
	if a.Data != nil {
		rest = append(rest, pair{"night_events", encodeActivityData(a.Data)})
	}
	rp, err := r.authed("/v2/activity", action, st.Chunked, rest...)
	if err != nil {
		r.err = err
		return
	}
	if !rp.valid || rp.status != 0 {
		if rp.valid {
			r.problem("/v2/activity %s: status %d, wanted 0", action, rp.status)
		}
		return
	}
	if action != "store" || len(rp.body) == 0 {
		return
	}
	var body struct {
		ID *int64 `json:"id"`
	}
	if err := json.Unmarshal(rp.body, &body); err != nil {
		r.problem("/v2/activity store: the body is not an object with an id")
		return
	}
	if body.ID != nil && *body.ID > 0 {
		r.lastActivityID = *body.ID
		r.res.ActivityID = *body.ID
	}
}

func (r *run) event(st Step) {
	ev := st.Event
	data := ev.Data
	if data == "" {
		data = "{}"
	}
	fields := []pair{{"type", strconv.Itoa(ev.Type)}, {"epoch", itoa(ev.Epoch)}, {"data", data}}
	userID := ev.UserID
	if userID == 0 {
		userID = r.userID
	}
	if userID != 0 {
		fields = append(fields, pair{"userid", itoa(userID)})
	}
	if ev.TTL != 0 {
		fields = append(fields, pair{"ttl_app", itoa(ev.TTL)})
	}
	rp, err := r.authed("/v2/event", "fire", st.Chunked, fields...)
	if err != nil {
		r.err = err
		return
	}
	if rp.valid && rp.status != 0 {
		r.problem("/v2/event fire: status %d, wanted 0", rp.status)
	}
}

func (r *run) deleteSession(st Step) {
	rp, err := r.authed("/session", "delete", st.Chunked)
	if err != nil {
		r.err = err
		return
	}
	if rp.valid && rp.status != 0 {
		r.problem("/session delete: status %d, wanted 0", rp.status)
	}
	r.sid = ""
}

func (r *run) drop() { _ = r.c.Close() }
