package bridgeapi

import "testing"

// The example of RFC 7636, appendix B.
func TestTheChallengeIsPKCEsS256(t *testing.T) {
	c := Challenge("dBjftJeZ4CVP-mB92K27uhbUJU1p1r_wW1gFWFOEjXk")
	if c != "E9Melhoa2OwvFrEMTJguCHaoeK1t8URWbuGJSstw-cM" || !ValidChallenge(c) {
		t.Fatal(c)
	}
	for _, bad := range []string{"", c[1:], c + "a", "=" + c[1:], "+" + c[1:]} {
		if ValidChallenge(bad) {
			t.Error(bad)
		}
	}
}
