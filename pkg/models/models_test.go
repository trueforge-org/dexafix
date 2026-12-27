package models

import "testing"

func TestJobActiveIsTrueOnlyForJobsThatCanStillRun(t *testing.T) {
	for state, want := range map[string]bool{
		JobQueued: true, JobRunning: true,
		JobSucceeded: false, JobFailed: false, JobCanceled: false, JobExpired: false, "": false, "unknown": false,
	} {
		if got := JobActive(state); got != want {
			t.Errorf("JobActive(%q) = %v, want %v", state, got, want)
		}
	}
}

func TestOnlyTheAdminRoleIsAnAdministrator(t *testing.T) {
	for role, want := range map[string]bool{RoleAdmin: true, RoleUser: false, "": false} {
		if got := (User{Role: role}).IsAdmin(); got != want {
			t.Errorf("role %q: IsAdmin = %v, want %v", role, got, want)
		}
	}
}

func TestAUsersLocationFallsBackToUTC(t *testing.T) {
	for _, tc := range []struct {
		zone string
		want string
	}{
		{"", "UTC"},
		{"Europe/Amsterdam", "Europe/Amsterdam"},
		{"Mars/Olympus", "UTC"},
	} {
		if got := (User{Timezone: tc.zone}).Location().String(); got != tc.want {
			t.Errorf("zone %q: Location = %q, want %q", tc.zone, got, tc.want)
		}
	}
}

func TestValidSexAcceptsTheThreeValuesAndNothing(t *testing.T) {
	for s, want := range map[string]bool{"": true, "male": true, "female": true, "intersex": true, "Male": false, "other": false, " male": false} {
		if got := ValidSex(s); got != want {
			t.Errorf("ValidSex(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestWithingsFamilyIsWithingsAndYOWOnly(t *testing.T) {
	for source, want := range map[string]bool{"withings": true, SourceYOW: true, "": false, "manual": false, "Withings": false, "yow2": false} {
		if got := WithingsFamily(source); got != want {
			t.Errorf("WithingsFamily(%q) = %v, want %v", source, got, want)
		}
	}
}
