package serverutils

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	log "github.com/sirupsen/logrus"
	"golang.org/x/crypto/bcrypt"

	"github.com/nDenerserve/SmartPi/models"
	"github.com/nDenerserve/SmartPi/smartpi/config"
	"github.com/nDenerserve/SmartPi/smartpi/devicetoken"

	"github.com/golang-jwt/jwt/v5"
)

// AdminGroup is the Linux group a session login's OS user must belong to in
// order to pass RequireAdminGroup. It is the same group the package's
// postinst already puts the smartpi system user into to let it manage
// NetworkManager (see etc/polkit-1/rules.d/58-smartpinetworkmanager.rules).
const AdminGroup = "smartpiadmin"

func CompareHashAndPassword(hashedPassword string, password []byte) bool {
	err := bcrypt.CompareHashAndPassword([]byte(hashedPassword), password)

	if err != nil {
		log.Println(err)
		return false
	}

	return true
}

func GenerateToken(user models.User, conf *config.SmartPiConfig) (string, error) {

	if conf.AppKey == "" || conf.AppKey == config.LegacyDefaultAppKey {
		return "", fmt.Errorf("no signing key configured")
	}
	hours := conf.SessionHours
	if hours <= 0 {
		hours = 24
	}
	now := time.Now()
	// exp: a token that leaks (browser storage, sniffed over HTTP) is only
	// usable for a limited time
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
		"username": user.Name,
		"role":     user.Role,
		"iss":      "enerserve",
		"iat":      now.Unix(),
		"exp":      now.Add(time.Duration(hours) * time.Hour).Unix(),
	})
	return token.SignedString([]byte(conf.AppKey))
}

// bearerToken extracts the token value from an "Authorization: Bearer <value>"
// header. It reports false if the header is missing or not in that exact
// two-part shape.
func bearerToken(r *http.Request) (string, bool) {
	parts := strings.Split(r.Header.Get("Authorization"), " ")
	if len(parts) != 2 {
		return "", false
	}
	return parts[1], true
}

// parseSessionToken parses and verifies bearer as a session JWT signed with
// conf.AppKey. It never accepts a device token (see devicetoken.Prefix) -
// callers that also need to accept those check devicetoken.LooksLikeToken
// first and take a different path entirely.
func parseSessionToken(bearer string, conf *config.SmartPiConfig) (*jwt.Token, error) {
	if conf.AppKey == "" || conf.AppKey == config.LegacyDefaultAppKey {
		return nil, fmt.Errorf("no signing key configured")
	}
	// only HS256, and an expiry is required: tokens issued before tokens
	// had one would otherwise stay valid forever
	return jwt.Parse(bearer, func(token *jwt.Token) (interface{}, error) {
		return []byte(conf.AppKey), nil
	}, jwt.WithValidMethods([]string{"HS256"}), jwt.WithExpirationRequired())
}

// DecryptUserdataFromToken resolves the human user behind a session token.
// It is only meaningful for session tokens - a device token has no OS user
// behind it, only the scopes it was granted at creation - so callers that
// also accept device tokens must check IsDeviceToken first and skip this for
// those requests rather than calling it and treating a resulting error as
// "unauthenticated".
func DecryptUserdataFromToken(r *http.Request, conf *config.SmartPiConfig) (models.User, error) {

	bearer, ok := bearerToken(r)
	if !ok {
		var errorObject models.Error
		errorObject.Message = "Invalid Token"
		return models.User{}, errorObject
	}

	token, err := parseSessionToken(bearer, conf)
	if err != nil {
		return models.User{}, err
	}

	if claims, ok := token.Claims.(jwt.MapClaims); ok && token.Valid {
		user := models.User{
			Name: claims["username"].(string),
			Role: rolesFromClaims(claims),
		}
		return user, nil
	}

	log.Printf("Invalid JWT Token")
	return models.User{}, err
}

// rolesFromClaims recovers the "role" claim GenerateToken embeds as
// user.Role. It comes back from jwt.Parse as []interface{} (the generic
// shape json.Unmarshal gives any array), not []string, so it needs
// converting one element at a time.
func rolesFromClaims(claims jwt.MapClaims) []string {
	raw, _ := claims["role"].([]interface{})
	roles := make([]string, 0, len(raw))
	for _, r := range raw {
		if s, ok := r.(string); ok {
			roles = append(roles, s)
		}
	}
	return roles
}

// IsDeviceToken reports whether the request's bearer token is a device token
// (see package devicetoken) rather than a session token. Handlers that gate
// on a per-user allowlist alongside TokenVerifyMiddleWare - AllowedDigitalOutUser,
// AllowedAnalogOut420mAUser and AllowedAnalogOut010VUser - use this to skip
// that allowlist for device tokens: a device token's access is already scoped per-token at creation
// time in the web UI, by an operator who is themselves already subject to
// that allowlist, so re-checking an OS username that a device token never
// had in the first place would only lock every device token out.
func IsDeviceToken(r *http.Request) bool {
	bearer, ok := bearerToken(r)
	return ok && devicetoken.LooksLikeToken(bearer)
}

// TokenVerifyMiddleWare gates next behind a bearer token that carries scope.
//
// A session token (a JWT signed with conf.AppKey) satisfies every scope, the
// same unconditional access it has always had - session tokens represent a
// logged-in human, and scoping human access is a separate, independent
// concern from this change. A device token only passes if it exists in
// tokens and was explicitly granted scope when it was created; everything
// else about it, including its validity, is decided by that lookup alone -
// it is neither signed nor time-limited.
func TokenVerifyMiddleWare(next http.HandlerFunc, conf *config.SmartPiConfig, tokens *devicetoken.Store, scope string) http.HandlerFunc {

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var errorObject models.Error

		bearer, ok := bearerToken(r)
		if !ok {
			logAuthRejected(r, "missing or malformed Authorization header")
			errorObject.Message = "Invalid token."
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}

		if devicetoken.LooksLikeToken(bearer) {
			tok, found := tokens.Lookup(bearer)
			if !found {
				logAuthRejected(r, "unknown or revoked device token")
				errorObject.Message = "Invalid token."
				RespondWithError(w, http.StatusUnauthorized, errorObject)
				return
			}
			if !tok.HasScope(scope) {
				logAuthRejected(r, fmt.Sprintf("device token %q (%s) lacks scope %q", tok.Label, tok.ID, scope))
				errorObject.Message = "Invalid token."
				RespondWithError(w, http.StatusUnauthorized, errorObject)
				return
			}
			tokens.TouchLastUsed(tok.ID)
			log.Debugf("%s %s authenticated with device token %q (%s)", r.Method, r.URL.Path, tok.Label, tok.ID)
			next.ServeHTTP(w, r)
			return
		}

		token, err := parseSessionToken(bearer, conf)
		if err != nil {
			logAuthRejected(r, "invalid session token: "+err.Error())
			errorObject.Message = err.Error()
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}
		if !token.Valid {
			logAuthRejected(r, "invalid session token")
			errorObject.Message = "Invalid token."
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}
		log.Debugf("%s %s authenticated with session token", r.Method, r.URL.Path)
		next.ServeHTTP(w, r)
	})

}

// logAuthRejected logs a rejected request at Warn level - unlike a successful
// authentication (logged at Debug, since it is the routine case), a rejection
// is worth seeing without first having to turn the log level up, since it is
// the one thing an operator debugging "nothing seems to arrive" actually
// needs: whether the request reached the server at all, and if so why it was
// turned away. It never includes the bearer value itself.
func logAuthRejected(r *http.Request, reason string) {
	log.Warnf("Rejected %s %s from %s: %s", r.Method, r.URL.Path, r.RemoteAddr, reason)
}

// RequireSessionToken gates next behind a session token specifically - a
// device token is never accepted here, regardless of what scopes it carries.
// This is deliberately stricter than TokenVerifyMiddleWare and used only for
// the token-management endpoints themselves: if a device token could manage
// tokens, a leaked digitalout-scoped token could mint itself a
// config:write-scoped replacement, and per-token scoping would stop meaning
// anything.
func RequireSessionToken(next http.HandlerFunc, conf *config.SmartPiConfig) http.HandlerFunc {

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var errorObject models.Error

		bearer, ok := bearerToken(r)
		if !ok {
			logAuthRejected(r, "missing or malformed Authorization header")
			errorObject.Message = "Invalid token."
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}
		if devicetoken.LooksLikeToken(bearer) {
			logAuthRejected(r, "device token used against a session-only endpoint")
			errorObject.Message = "Invalid token."
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}

		token, err := parseSessionToken(bearer, conf)
		if err != nil {
			logAuthRejected(r, "invalid session token: "+err.Error())
			errorObject.Message = err.Error()
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}
		if !token.Valid {
			logAuthRejected(r, "invalid session token")
			errorObject.Message = "Invalid token."
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}
		next.ServeHTTP(w, r)
	})

}

// RequireAdminGroup wraps next so that, for a session token (a logged-in
// human), the caller's OS user must belong to AdminGroup. It leaves device
// tokens untouched - a device token's access was already scoped by an admin
// at creation time, and it has no OS user to check group membership
// against in the first place, same rationale as IsDeviceToken's other
// callers (e.g. SetDigitalout's per-user allowlist).
//
// It only adds a group check on top of an already-authenticated request: it
// must wrap the route's existing TokenVerifyMiddleWare or RequireSessionToken
// call, never replace it, since it does not itself verify a device token's
// scope or a session token's signature.
func RequireAdminGroup(next http.HandlerFunc, conf *config.SmartPiConfig) http.HandlerFunc {

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if IsDeviceToken(r) {
			next.ServeHTTP(w, r)
			return
		}

		var errorObject models.Error

		user, err := DecryptUserdataFromToken(r, conf)
		if err != nil {
			logAuthRejected(r, "invalid session token: "+err.Error())
			errorObject.Message = "Invalid token."
			RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}
		if !slices.Contains(user.Role, AdminGroup) {
			logAuthRejected(r, fmt.Sprintf("user %q is not a member of %s", user.Name, AdminGroup))
			errorObject.Message = "Forbidden."
			RespondWithError(w, http.StatusForbidden, errorObject)
			return
		}
		next.ServeHTTP(w, r)
	})

}

func RespondWithError(w http.ResponseWriter, status int, error models.Error) {
	// EnableCors(&w)
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(error)
}

func ResponseJSON(w http.ResponseWriter, data interface{}) {
	// EnableCors(&w)
	json.NewEncoder(w).Encode(data)
}

// RequireLoginIfSecure protects the measured values (live data, charts,
// CSV export) when "secure_values" is on in /etc/smartpi (settings
// "Security / Users"): then a session token or a device token with the
// values:read scope is needed, exactly as TokenVerifyMiddleWare checks it.
// Off (the default), the values stay open as before, for local displays,
// e.manager and similar clients without a token. conf is read per request,
// so switching the setting takes effect without a restart.
func RequireLoginIfSecure(next http.HandlerFunc, conf *config.SmartPiConfig, tokens *devicetoken.Store) http.HandlerFunc {
	protected := TokenVerifyMiddleWare(next, conf, tokens, devicetoken.ScopeValuesRead)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !conf.SecureValues {
			next.ServeHTTP(w, r)
			return
		}
		protected.ServeHTTP(w, r)
	})
}
