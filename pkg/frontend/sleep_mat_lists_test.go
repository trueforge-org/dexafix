package frontend

import (
	"net/http"
	"strings"
	"testing"
)

// A Sleep mat is one device: it is listed among the Sleep mats, not as an empty scale.

const memberMatHouseholdJSON = `{"id":8,"name":"Gym","owner":false,
 "members":[{"user_id":1,"name":"root","owner":false},{"user_id":2,"name":"Sam","owner":true}],
 "scales":[{"device_id":6,"label":"Locker","time_zone":"UTC","enabled":true,"last_seen_at":"2026-12-05T07:12:00Z"}],
 "mats":[{"device_id":9,"household_id":8,"label":"Bedroom","time_zone":"Europe/Amsterdam","enabled":true,"last_seen_at":"2026-12-05T07:12:00Z","owner":false},
  {"device_id":10,"household_id":8,"label":"Spare","time_zone":"UTC","enabled":false,"owner":false}]}`

const ownedMatHouseholdJSON = `{"id":7,"name":"Home","owner":true,
 "members":[{"user_id":1,"name":"root","owner":true},{"user_id":2,"name":"Sam","owner":false}],
 "scales":[{"device_id":4,"label":"Bathroom","time_zone":"Europe/Amsterdam","enabled":true,"last_seen_at":"2026-12-05T07:12:00Z"}],
 "mats":[{"device_id":5,"household_id":7,"label":"Bedroom","time_zone":"Europe/Amsterdam","enabled":true,"owner":true}]}`

const adminMatHouseholdsJSON = `{"creation":"users","households":[
 {"id":7,"name":"Home","no_owner":true,"members":[{"user_id":2,"username":"sam","name":"Sam","owner":false,"state":"declined"}],
  "scales":[{"device_id":4,"label":"Bathroom","enabled":false},{"device_id":5,"label":"Hall","enabled":true}],
  "mats":[{"device_id":9,"household_id":7,"label":"Bedroom","time_zone":"UTC","enabled":true,"owner":false}]},
 {"id":8,"name":"Empty","no_owner":true,"members":[],"scales":[]}]}`

const myScalesWithMatsJSON = `{
 "devices":[{"device_id":1,"label":"Bathroom","owner":true}],
 "mats":[{"device_id":9,"household_id":7,"label":"Bedroom","time_zone":"Europe/Amsterdam","enabled":true,"owner":true},
  {"device_id":10,"household_id":8,"label":"Guest room","time_zone":"UTC","enabled":true,"owner":false}],
 "unassigned":[],"received":[],"notices":[]}`

const householdSleepMatJSON = `{"from":"2026-02-01T00:00:00Z","to":"2026-03-01T00:00:00Z","devices":[{"device_id":5,"mac":"001122AABBCC",` +
	`"label":"Bedroom","time_zone":"Europe/Amsterdam","enabled":true,"firmware":129,"bootloader":6,"state":"pending","last_secure":false,` +
	`"household_id":7,"household":"Home","members":[],"sleepers":[],"unassigned":[]}]}`

func TestAMemberSeesTheSleepMatsOfTheHousehold(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, memberMatHouseholdJSON), "GET", "/users/1/households/8")
	res := fs.get("/u/1/households/8")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, "Locker", "Sleep mats", "Bedroom", "Europe/Amsterdam", "2026-12-05 07:12", "<td>On</td>", "Spare", "<td>Off</td>")
	for _, absent := range []string{`href="/u/1/households/8/sleep/9"`, `href="/u/1/households/8/sleep/10"`} {
		if strings.Contains(res.body, absent) {
			t.Errorf("a member who is not an owner got %q", absent)
		}
	}
	// Without mats the household page is as it was.
	fs.fail(answering(200, memberHouseholdJSON), "GET", "/users/1/households/8")
	if body := fs.get("/u/1/households/8").body; strings.Contains(body, "Sleep mats") {
		t.Error("a household without a mat shows the Sleep mats list")
	}
}

func TestTheOwnerHouseholdPageShowsTheMatOnce(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, ownedMatHouseholdJSON), "GET", "/users/1/households/7")
	fs.fail(answering(200, `{"weigh_ins":[]}`), "GET", "/users/1/households/7/unassigned")
	fs.fail(answering(200, householdSleepMatJSON), "GET", "/users/1/households/7/sleep")
	res := fs.get("/u/1/households/7")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, "Bathroom", `href="/u/1/scales/4"`, "Sleep mat ·", `href="/u/1/households/7/sleep/5"`)
	if n := strings.Count(res.body, `href="/u/1/households/7/sleep/5"`); n != 1 {
		t.Errorf("the owner's page links the mat %d times, want once", n)
	}
	if strings.Contains(res.body, `href="/u/1/scales/5"`) || strings.Contains(res.body, "Scale · Last seen: never. 0 of 8 places taken.") {
		t.Error("the mat is listed as an empty scale again")
	}
	// The owner's devices page lists it once too.
	contains(t, fs.get("/u/1/households/7/devices").body, "Sleep mat", "Bedroom", `href="/u/1/households/7/sleep/5"`)
}

func TestTheAdminHouseholdsPageListsSleepMats(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, adminMatHouseholdsJSON), "GET", "/admin/households")
	list := fs.get("/admin/households").body
	contains(t, list, "2 scales · 1 Sleep mat", "0 scales")
	one := fs.get("/admin/households/7")
	if one.code != http.StatusOK {
		t.Fatalf("%d %s", one.code, one.body)
	}
	contains(t, one.body, "Scales", `href="/admin/scales/4">Bathroom</a>`, "Sleep mats", `href="/admin/sleep/9">Bedroom</a>`)
	contains(t, fs.get("/admin/households/8").body, "No scale.")
	if strings.Contains(fs.get("/admin/households/8").body, "Sleep mats") {
		t.Error("a household without a mat shows the Sleep mats section")
	}
}

func TestMyDevicesListsSleepMatsWithALinkForOwners(t *testing.T) {
	fs := newFaultStack(t)
	fs.fail(answering(200, myScalesWithMatsJSON), "GET", "/users/1/devices")
	res := fs.get("/u/1/scales")
	if res.code != http.StatusOK {
		t.Fatalf("%d %s", res.code, res.body)
	}
	contains(t, res.body, "Sleep mats", `href="/u/1/households/7/sleep/9">Bedroom</a>`, "Owner</span>", "Guest room")
	if strings.Contains(res.body, `href="/u/1/households/8/sleep/10"`) {
		t.Error("a member who is not an owner got the link to the mat's page")
	}
	// Without mats the list is not there.
	fs.fail(answering(200, myScalesJSON), "GET", "/users/1/devices")
	if body := fs.get("/u/1/scales").body; strings.Contains(body, "Sleep mats") {
		t.Error("My devices shows Sleep mats without a mat")
	}
}
