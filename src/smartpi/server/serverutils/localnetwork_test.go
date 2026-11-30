package serverutils

import (
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
)

func withInterfaces(t *testing.T, cidrs ...string) {
	t.Helper()
	var addrs []net.Addr
	for _, c := range cidrs {
		ip, n, err := net.ParseCIDR(c)
		if err != nil {
			t.Fatal(err)
		}
		n.IP = ip // an interface address keeps its host part
		addrs = append(addrs, n)
	}
	saved := interfaceAddrs
	interfaceAddrs = func() ([]net.Addr, error) { return addrs, nil }
	t.Cleanup(func() { interfaceAddrs = saved })
}

func TestIsLocalNetwork(t *testing.T) {
	withInterfaces(t, "10.1.0.171/24", "fe80::ba27:ebff:fe13:9c49/64", "fd00:1::171/64")
	cases := map[string]bool{
		"10.1.0.50:40000":      true,  // same subnet
		"10.1.0.255:1":         true,  // still inside the prefix
		"10.1.1.5:40000":       false, // other private subnet
		"192.168.178.20:40000": false, // private, but not attached
		"203.0.113.7:40000":    false, // internet
		"127.0.0.1:5000":       true,  // the device itself
		"[::1]:5000":           true,
		"[fe80::1]:5000":       true, // same link
		"[fd00:1::99]:5000":    true,
		"[2001:db8::1]:5000":   false,
		"not-an-address":       false,
	}
	for addr, want := range cases {
		r := httptest.NewRequest("GET", "/api/all/all/now", nil)
		r.RemoteAddr = addr
		if got := IsLocalNetwork(r); got != want {
			t.Errorf("IsLocalNetwork(%q) = %v, want %v", addr, got, want)
		}
	}
}

// X-Forwarded-For must not make a remote client local.
func TestIsLocalNetworkIgnoresForwardedHeaders(t *testing.T) {
	withInterfaces(t, "10.1.0.171/24")
	r := httptest.NewRequest("GET", "/api/all/all/now", nil)
	r.RemoteAddr = "203.0.113.7:40000"
	r.Header.Set("X-Forwarded-For", "10.1.0.50")
	r.Header.Set("X-Real-IP", "10.1.0.50")
	if IsLocalNetwork(r) {
		t.Fatal("forwarded headers made a remote client local")
	}
}

func TestRequireLoginIfSecureExceptLocal(t *testing.T) {
	withInterfaces(t, "10.1.0.171/24")
	conf := testConfig(t)
	store := testStore(t)
	session := sessionToken(t, conf, "jens")

	called := false
	next := func(http.ResponseWriter, *http.Request) { called = true }
	mw := RequireLoginIfSecureExceptLocal(next, conf, store)

	cases := []struct {
		secure bool
		remote string
		bearer string
		want   bool
		name   string
	}{
		{false, "203.0.113.7:1", "", true, "off, remote, no token"},
		{true, "10.1.0.50:1", "", true, "on, local, no token"},
		{true, "10.1.0.50:1", "garbage", true, "on, local, invalid token"},
		{true, "203.0.113.7:1", "", false, "on, remote, no token"},
		{true, "203.0.113.7:1", session, true, "on, remote, session token"},
	}
	for _, c := range cases {
		conf.SecureValues = c.secure
		called = false
		r := httptest.NewRequest("GET", "/api/all/all/now", nil)
		r.RemoteAddr = c.remote
		if c.bearer != "" {
			r.Header.Set("Authorization", "Bearer "+c.bearer)
		}
		rec := httptest.NewRecorder()
		mw.ServeHTTP(rec, r)
		if called != c.want {
			t.Errorf("%s: called=%v code=%d, want called=%v", c.name, called, rec.Code, c.want)
		}
	}
}
