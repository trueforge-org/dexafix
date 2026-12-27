package scaleproto

import (
	"errors"
	"time"
)

// CTP is the time-zone triplet of a session reply: the current UTC offset in seconds, the time of
// the next change of offset (0 for none) and the offset after it.
type CTP struct {
	Goff  int   `json:"goff"`
	Dst   int64 `json:"dst"`
	Ngoff int   `json:"ngoff"`
}

// ErrZone is returned for a zone name that is empty, "Local" or unknown.
var ErrZone = errors.New("unsupported time zone")

func offsetAt(loc *time.Location, at int64) int {
	_, off := time.Unix(at, 0).In(loc).Zone()
	return off
}

// ZoneTriplet gives the offset of an IANA zone at a Unix time and the next change of offset within
// 157 weeks, found to the exact second. Weekly probes find the transition, and a binary search
// refines it, as YOW does. It is checked against YOW's contracts/time/v1/vectors.json.
//
// yow:mirror server/ts/scale_api.ts#zoneTriplet
func ZoneTriplet(zone string, at int64) (CTP, error) {
	if zone == "" || zone == "Local" {
		return CTP{}, ErrZone
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return CTP{}, ErrZone
	}
	goff := offsetAt(loc, at)
	previous := at
	for week := int64(1); week <= 157; week++ {
		probe := at + week*7*86400
		if offsetAt(loc, probe) != goff {
			lo, hi := previous, probe
			for lo+1 < hi {
				mid := lo + (hi-lo)/2
				if offsetAt(loc, mid) == goff {
					lo = mid
				} else {
					hi = mid
				}
			}
			return CTP{Goff: goff, Dst: hi, Ngoff: offsetAt(loc, hi)}, nil
		}
		previous = probe
	}
	return CTP{Goff: goff, Dst: 0, Ngoff: goff}, nil
}
