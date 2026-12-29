package matstore

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"

	"github.com/valkey-io/valkey-go"
)

// Valkey implements State with keys under the prefix "wsm02:" that expire by themselves. Every
// command is bounded by a timeout, and any error is returned, never papered over: the caller
// refuses. The scripts name keys they do not declare, so a cluster is not supported (like the rest
// of the Valkey state, which assumes one server).
//
//	wsm02:codes          sorted set, member = code, score = issue time (ms)
//	wsm02:addr:<addr>    sorted set of the codes of one address
//	wsm02:code:<code>    the address of a code, with the code's life
//	wsm02:sess:<hash>    JSON of a session, with its life
//	wsm02:sessdev:<id>   sorted set of the session hashes of a device, score = issue time (ms)
type Valkey struct{ c valkey.Client }

var _ State = (*Valkey)(nil)

const (
	valkeyPrefix  = "wsm02:"
	valkeyTimeout = 2 * time.Second
)

// NewValkey returns the state on a client, such as valkeystate's Raw().
func NewValkey(c valkey.Client) *Valkey { return &Valkey{c: c} }

func (v *Valkey) do(ctx context.Context, args ...string) valkey.ValkeyResult {
	ctx, cancel := context.WithTimeout(ctx, valkeyTimeout)
	defer cancel()
	return v.c.Do(ctx, v.c.B().Arbitrary(args[0]).Args(args[1:]...).Build())
}

func ms(t time.Time) string { return strconv.FormatInt(t.UnixMilli(), 10) }

const issueScript = `
local cutoff = tonumber(ARGV[2]) - tonumber(ARGV[3])
local p = ARGV[7]
redis.call('ZREMRANGEBYSCORE', KEYS[1], '-inf', cutoff)
redis.call('ZREMRANGEBYSCORE', KEYS[2], '-inf', cutoff)
if redis.call('ZSCORE', KEYS[1], ARGV[1]) then return -1 end
if redis.call('ZCARD', KEYS[2]) >= tonumber(ARGV[4]) then return 0 end
if redis.call('ZCARD', KEYS[1]) >= tonumber(ARGV[5]) then
  local members = redis.call('ZRANGE', KEYS[1], 0, -1)
  local count, owner = {}, {}
  for i, m in ipairs(members) do
    local a = redis.call('GET', p .. 'code:' .. m)
    if not a then a = '' end
    owner[i] = a
    count[a] = (count[a] or 0) + 1
  end
  local best, bestn = 0, 0
  for i = 1, #members do
    if count[owner[i]] > bestn then best, bestn = i, count[owner[i]] end
  end
  redis.call('ZREM', KEYS[1], members[best])
  redis.call('ZREM', p .. 'addr:' .. owner[best], members[best])
  redis.call('DEL', p .. 'code:' .. members[best])
end
redis.call('ZADD', KEYS[1], ARGV[2], ARGV[1])
redis.call('ZADD', KEYS[2], ARGV[2], ARGV[1])
redis.call('SET', p .. 'code:' .. ARGV[1], ARGV[6], 'PX', ARGV[3])
redis.call('PEXPIRE', KEYS[1], ARGV[3])
redis.call('PEXPIRE', KEYS[2], ARGV[3])
return 1
`

// liveScript returns code, score, address for the live codes, newest first; a code whose own key
// has expired is left out.
const liveScript = `
local m = redis.call('ZREVRANGEBYSCORE', KEYS[1], '+inf', '(' .. ARGV[1], 'WITHSCORES', 'LIMIT', 0, ARGV[2])
local out = {}
for i = 1, #m, 2 do
  local a = redis.call('GET', ARGV[3] .. 'code:' .. m[i])
  if a then
    out[#out + 1] = m[i]
    out[#out + 1] = m[i + 1]
    out[#out + 1] = a
  end
end
return out
`

const consumeScript = `
local s = redis.call('ZSCORE', KEYS[1], ARGV[1])
if not s or tonumber(s) <= tonumber(ARGV[2]) then return 0 end
local a = redis.call('GET', ARGV[3] .. 'code:' .. ARGV[1])
redis.call('ZREM', KEYS[1], ARGV[1])
if a then redis.call('ZREM', ARGV[3] .. 'addr:' .. a, ARGV[1]) end
redis.call('DEL', ARGV[3] .. 'code:' .. ARGV[1])
return 1
`

// sessionScript stores a session, drops the expired members of the device's index, and drops the
// oldest sessions while the device already holds the maximum.
const sessionScript = `
local p = ARGV[6]
local members = redis.call('ZRANGE', KEYS[2], 0, -1)
for _, m in ipairs(members) do
  if redis.call('EXISTS', p .. 'sess:' .. m) == 0 then
    redis.call('ZREM', KEYS[2], m)
  end
end
while redis.call('ZCARD', KEYS[2]) >= tonumber(ARGV[5]) do
  local old = redis.call('ZRANGE', KEYS[2], 0, 0)[1]
  if not old then break end
  redis.call('ZREM', KEYS[2], old)
  redis.call('DEL', p .. 'sess:' .. old)
end
redis.call('SET', KEYS[1], ARGV[1], 'PX', ARGV[2])
redis.call('ZADD', KEYS[2], ARGV[4], ARGV[3])
if redis.call('PTTL', KEYS[2]) < tonumber(ARGV[2]) then redis.call('PEXPIRE', KEYS[2], ARGV[2]) end
return 1
`

func (v *Valkey) IssueCode(ctx context.Context, addrKey, code string, now time.Time) error {
	n, err := v.do(ctx, "EVAL", issueScript, "2", valkeyPrefix+"codes", valkeyPrefix+"addr:"+addrKey,
		code, ms(now), strconv.FormatInt(CodeTTL.Milliseconds(), 10), strconv.Itoa(MaxCodesPerAddr),
		strconv.Itoa(PoolCap), addrKey, valkeyPrefix).AsInt64()
	switch {
	case err != nil:
		return err
	case n < 0:
		return ErrDuplicate
	case n == 0:
		return ErrTooManyCodes
	}
	return nil
}

func (v *Valkey) LiveCodes(ctx context.Context, now time.Time) ([]Code, error) {
	flat, err := v.do(ctx, "EVAL", liveScript, "1", valkeyPrefix+"codes", ms(now.Add(-CodeTTL)), strconv.Itoa(PoolCap), valkeyPrefix).AsStrSlice()
	if err != nil {
		return nil, err
	}
	out := make([]Code, 0, len(flat)/3)
	for i := 0; i+2 < len(flat); i += 3 {
		score, _ := strconv.ParseFloat(flat[i+1], 64)
		out = append(out, Code{AddrKey: flat[i+2], Code: flat[i], IssuedAt: time.UnixMilli(int64(score)).UTC()})
	}
	return out, nil
}

func (v *Valkey) ConsumeCode(ctx context.Context, code string, now time.Time) error {
	n, err := v.do(ctx, "EVAL", consumeScript, "1", valkeyPrefix+"codes", code, ms(now.Add(-CodeTTL)), valkeyPrefix).AsInt64()
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return nil
}

type sessionJSON struct {
	DeviceID  int64  `json:"d"`
	AddrKey   string `json:"a"`
	IssuedAt  int64  `json:"i"`
	ExpiresAt int64  `json:"e"`
}

func (v *Valkey) CreateSession(ctx context.Context, s Session, now time.Time) error {
	life := s.ExpiresAt.Sub(now)
	if life <= 0 {
		return ErrExpired
	}
	body, _ := json.Marshal(sessionJSON{DeviceID: s.DeviceID, AddrKey: s.AddrKey, IssuedAt: now.UnixMilli(), ExpiresAt: s.ExpiresAt.UnixMilli()})
	return v.do(ctx, "EVAL", sessionScript, "2", valkeyPrefix+"sess:"+s.TokenHash,
		valkeyPrefix+"sessdev:"+strconv.FormatInt(s.DeviceID, 10), string(body), strconv.FormatInt(life.Milliseconds()+1, 10),
		s.TokenHash, ms(now), strconv.Itoa(MaxSessionsPerDevice), valkeyPrefix).Error()
}

func (v *Valkey) Session(ctx context.Context, tokenHash string, now time.Time) (Session, error) {
	raw, err := v.do(ctx, "GET", valkeyPrefix+"sess:"+tokenHash).ToString()
	if valkey.IsValkeyNil(err) {
		return Session{}, ErrNotFound
	}
	if err != nil {
		return Session{}, err
	}
	var j sessionJSON
	if err := json.Unmarshal([]byte(raw), &j); err != nil {
		return Session{}, err
	}
	exp := time.UnixMilli(j.ExpiresAt).UTC()
	if !exp.After(now) {
		return Session{}, ErrNotFound
	}
	return Session{TokenHash: tokenHash, DeviceID: j.DeviceID, AddrKey: j.AddrKey,
		IssuedAt: time.UnixMilli(j.IssuedAt).UTC(), ExpiresAt: exp}, nil
}

func (v *Valkey) DeleteSession(ctx context.Context, tokenHash string) error {
	raw, err := v.do(ctx, "GET", valkeyPrefix+"sess:"+tokenHash).ToString()
	if valkey.IsValkeyNil(err) {
		return v.do(ctx, "DEL", valkeyPrefix+"sess:"+tokenHash).Error()
	}
	if err != nil {
		return err
	}
	var j sessionJSON
	if err := json.Unmarshal([]byte(raw), &j); err != nil {
		return err
	}
	return errors.Join(
		v.do(ctx, "DEL", valkeyPrefix+"sess:"+tokenHash).Error(),
		v.do(ctx, "ZREM", valkeyPrefix+"sessdev:"+strconv.FormatInt(j.DeviceID, 10), tokenHash).Error(),
	)
}

func (v *Valkey) DeleteDeviceSessions(ctx context.Context, deviceID int64) error {
	set := valkeyPrefix + "sessdev:" + strconv.FormatInt(deviceID, 10)
	hashes, err := v.do(ctx, "ZRANGE", set, "0", "-1").AsStrSlice()
	if err != nil {
		return err
	}
	keys := []string{"DEL", set}
	for _, h := range hashes {
		keys = append(keys, valkeyPrefix+"sess:"+h)
	}
	return v.do(ctx, keys...).Error()
}

// Purge does nothing: every key carries its own life.
func (v *Valkey) Purge(context.Context, time.Time, int) (int64, error) {
	return 0, nil
}
