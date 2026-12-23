package frontend

import "testing"

func TestEveryReasonAWeighInHasNoOwnerIsSaidInWords(t *testing.T) {
	for reason, want := range map[string]string{
		"unsure_user": "The scale could not tell who it was", "untrusted_time": "The scale's clock was wrong",
		"day_taken": "That day already has a reading from another source", "rejected": "Sent back as not theirs", "": "Unknown",
	} {
		if got := whyUnassigned(reason); got != want {
			t.Errorf("%q: %q", reason, got)
		}
	}
}
