package scalesim

import (
	"crypto/md5"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
)

// pair is one form field; the order is kept, and a name may repeat (userid).
type pair struct{ k, v string }

// escape percent-encodes a form component (the unreserved characters stay, a space is "+").
func escape(s string) string {
	const hexDigits = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_', c == '.', c == '~':
			b.WriteByte(c)
		case c == ' ':
			b.WriteByte('+')
		default:
			b.WriteByte('%')
			b.WriteByte(hexDigits[c>>4])
			b.WriteByte(hexDigits[c&15])
		}
	}
	return b.String()
}

// formEncode writes application/x-www-form-urlencoded in the order given.
func formEncode(pairs []pair) string {
	parts := make([]string, len(pairs))
	for i, p := range pairs {
		parts[i] = escape(p.k) + "=" + escape(p.v)
	}
	return strings.Join(parts, "&")
}

func lookup(pairs []pair, k string) string {
	for _, p := range pairs {
		if p.k == k {
			return p.v
		}
	}
	return ""
}

// loginHash is the login proof: hex of the SHA-256 (or MD5) of "<auth as sent>:<secret>:<once>".
func loginHash(sha bool, auth, secret, once string) string {
	material := []byte(auth + ":" + secret + ":" + once)
	if sha {
		sum := sha256.Sum256(material)
		return hex.EncodeToString(sum[:])
	}
	sum := md5.Sum(material)
	return hex.EncodeToString(sum[:])
}

// measure is one value of a group.
type measure struct {
	typ, value, unit int
	position         int // 0: not sent
}

// group is one measurement group of a batchstore upload.
type group struct {
	meastime int64
	measures []measure
}

// groupsJSON writes {"measuregrps":[...]} compactly, as the scale does (numbers only).
func groupsJSON(gs []group) string {
	var b strings.Builder
	b.WriteString(`{"measuregrps":[`)
	for i, g := range gs {
		if i > 0 {
			b.WriteByte(',')
		}
		b.WriteString(`{"meastime":` + strconv.FormatInt(g.meastime, 10) + `,"algo":0,"measures":[`)
		for j, m := range g.measures {
			if j > 0 {
				b.WriteByte(',')
			}
			b.WriteString(`{"type":` + strconv.Itoa(m.typ) + `,"value":` + strconv.Itoa(m.value) + `,"unit":` + strconv.Itoa(m.unit))
			if m.position != 0 {
				b.WriteString(`,"position":` + strconv.Itoa(m.position))
			}
			b.WriteByte('}')
		}
		b.WriteString("]}")
	}
	b.WriteString("]}")
	return b.String()
}

func isHex(s string, n int) bool {
	if len(s) != n {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
