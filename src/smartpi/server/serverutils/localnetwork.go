package serverutils

import (
	"net"
	"net/http"

	"github.com/nDenerserve/SmartPi/smartpi/config"
	"github.com/nDenerserve/SmartPi/smartpi/devicetoken"
)

// interfaceAddrs is net.InterfaceAddrs; a variable so tests can supply the
// device's networks.
var interfaceAddrs = net.InterfaceAddrs

// IsLocalNetwork reports whether the request comes from the device itself
// or from a host in one of the subnets the device is directly attached to
// (its own interface addresses and prefixes, IPv4 and IPv6). It looks only
// at the TCP peer address, never at X-Forwarded-For or similar headers,
// which any client can set. Private address ranges as such do not count:
// a client behind a VPN or in another subnet has to log in.
func IsLocalNetwork(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	ip := net.ParseIP(host)
	if ip == nil {
		return false
	}
	if ip.IsLoopback() {
		return true
	}
	addrs, err := interfaceAddrs()
	if err != nil {
		return false
	}
	for _, a := range addrs {
		if n, ok := a.(*net.IPNet); ok && n.Contains(ip) {
			return true
		}
	}
	return false
}

// RequireLoginIfSecureExceptLocal is RequireLoginIfSecure for the e.manager
// endpoint /api/all/all/now: clients in the local network (IsLocalNetwork)
// always get the values, with or without a token, so an e.manager keeps
// working when "secure_values" is switched on. Clients outside need a
// session token or a values:read device token, as for the other values.
func RequireLoginIfSecureExceptLocal(next http.HandlerFunc, conf *config.SmartPiConfig, tokens *devicetoken.Store) http.HandlerFunc {
	protected := RequireLoginIfSecure(next, conf, tokens)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if conf.SecureValues && IsLocalNetwork(r) {
			next.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})
}
