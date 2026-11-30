package serverutils

import (
	"net/http"
	"testing"

	"github.com/nDenerserve/SmartPi/smartpi/devicetoken"
)

// Measured values stay open while "secure_values" is off and need a session
// token or a values:read device token while it is on - switched per request.
func TestRequireLoginIfSecure(t *testing.T) {
	conf := testConfig(t)
	store := testStore(t)
	session := sessionToken(t, conf, "jens")
	reader, _ := store.Create("home-assistant", []string{devicetoken.ScopeValuesRead}, "jens")
	other, _ := store.Create("node-red", []string{devicetoken.ScopeDigitalOut}, "jens")

	called := false
	next := func(http.ResponseWriter, *http.Request) { called = true }
	mw := RequireLoginIfSecure(next, conf, store)

	cases := []struct {
		secure bool
		bearer string
		want   bool
		name   string
	}{
		{false, "", true, "off, no token"},
		{true, "", false, "on, no token"},
		{true, "garbage", false, "on, invalid token"},
		{true, session, true, "on, session token"},
		{true, reader.Secret, true, "on, values:read device token"},
		{true, other.Secret, false, "on, device token without values:read"},
		{false, "", true, "off again, no token"},
	}
	for _, c := range cases {
		conf.SecureValues = c.secure
		called = false
		rec := serveWith(mw, c.bearer)
		if called != c.want {
			t.Errorf("%s: called=%v code=%d, want called=%v", c.name, called, rec.Code, c.want)
		}
		if !c.want && rec.Code != http.StatusUnauthorized {
			t.Errorf("%s: code=%d, want 401", c.name, rec.Code)
		}
	}
}
