package controllers

import (
	"encoding/json"

	"github.com/gorilla/mux"
	"github.com/nDenerserve/SmartPi/models"
	"github.com/nDenerserve/SmartPi/smartpi/config"
	linuxtoolsRepository "github.com/nDenerserve/SmartPi/smartpi/server/repository/linuxtools"
	userRepository "github.com/nDenerserve/SmartPi/smartpi/server/repository/user"
	"github.com/nDenerserve/SmartPi/smartpi/server/serverutils"
	log "github.com/sirupsen/logrus"

	"net/http"
)

func (c Controller) Login(conf *config.SmartPiConfig) http.HandlerFunc {

	return func(w http.ResponseWriter, r *http.Request) {

		var user models.User
		var credentials models.Credentials
		var jwt models.JWT
		var error models.Error
		// spew.Dump(r.Body)
		// fmt.Println(r.Body)
		json.NewDecoder(r.Body).Decode(&credentials)

		if credentials.Username == "" {
			error.Message = "Username is missing."
			serverutils.RespondWithError(w, http.StatusBadRequest, error)
			return
		}
		if credentials.Password == "" {
			error.Message = "Password is missing."
			serverutils.RespondWithError(w, http.StatusBadRequest, error)
			return
		}

		// only plain Linux account names: anything else (line breaks,
		// spaces, shell characters) cannot be a valid login and is
		// rejected with the same answer as a wrong password
		if !linuxtoolsRepository.ValidUsername(credentials.Username) {
			error.Message = "User does not exist or password wrong."
			serverutils.RespondWithError(w, http.StatusUnauthorized, error)
			return
		}

		userRepo := userRepository.UserRepository{}

		user, err := userRepo.ReadUser(credentials.Username, credentials.Password, user)

		if err == userRepository.ErrPasswordChangeRequired {
			// correct password, but the account's password has to be
			// changed first (e.g. the image's default password): the GUI
			// asks for a new one and sends it to InitialPassword
			w.WriteHeader(http.StatusForbidden)
			serverutils.ResponseJSON(w, passwordChangeRequiredResponse{
				Message:                err.Error(),
				PasswordChangeRequired: true,
			})
			return
		}
		if err != nil {
			error.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusUnauthorized, error)
			return
		}

		token, err := serverutils.GenerateToken(user, conf)

		if err != nil {
			log.Error(err)
			error.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusInternalServerError, error)
			return
		}

		w.WriteHeader(http.StatusOK)
		jwt.Token = token

		serverutils.ResponseJSON(w, jwt)
	}
}

// passwordChangeRequiredResponse is Login's 403 answer for a correct
// password that has to be changed first.
type passwordChangeRequiredResponse struct {
	Message                string `json:"message"`
	PasswordChangeRequired bool   `json:"passwordChangeRequired"`
}

// initialPasswordRequest is the body of POST /api/v1/login/initialpassword.
type initialPasswordRequest struct {
	Username    string `json:"username"`
	Password    string `json:"password"`
	NewPassword string `json:"newpassword"`
}

// InitialPassword sets the new password of an account whose password has
// to be changed before it may log in (Login answered 403 with
// passwordChangeRequired), and logs it in: the answer is the same token
// Login returns. Unauthenticated like Login, so it only works with the
// account's current password and only while a change is required - an
// account in normal state changes its password via the settings page.
// chpasswd records the change date, which clears the "change required"
// marker for SSH and the console too.
func (c Controller) InitialPassword(conf *config.SmartPiConfig) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var errorObject models.Error

		var req initialPasswordRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			errorObject.Message = "Malformed request body."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}
		if req.Username == "" || req.Password == "" {
			errorObject.Message = "Username or password is missing."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}
		if len(req.NewPassword) < minInitialPasswordLength {
			errorObject.Message = "The new password is too short."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}
		if req.NewPassword == req.Password {
			errorObject.Message = "The new password must differ from the current one."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}
		if !linuxtoolsRepository.ValidUsername(req.Username) {
			errorObject.Message = "User does not exist or password wrong."
			serverutils.RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}

		userRepo := userRepository.UserRepository{}
		switch userRepo.PasswordState(req.Username, req.Password) {
		case linuxtoolsRepository.PasswordChangeRequired:
		case linuxtoolsRepository.PasswordValid:
			errorObject.Message = "No password change required."
			serverutils.RespondWithError(w, http.StatusConflict, errorObject)
			return
		default:
			errorObject.Message = "User does not exist or password wrong."
			serverutils.RespondWithError(w, http.StatusUnauthorized, errorObject)
			return
		}

		if err := userRepo.ChangePassword(req.Username, req.NewPassword); err != nil {
			log.Error(err)
			errorObject.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusInternalServerError, errorObject)
			return
		}
		log.Infof("initial password of %s changed", req.Username)

		var user models.User
		user, err := userRepo.ReadUser(req.Username, req.NewPassword, user)
		if err != nil {
			errorObject.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusInternalServerError, errorObject)
			return
		}
		token, err := serverutils.GenerateToken(user, conf)
		if err != nil {
			log.Error(err)
			errorObject.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusInternalServerError, errorObject)
			return
		}
		var jwt models.JWT
		jwt.Token = token
		serverutils.ResponseJSON(w, jwt)
	}
}

// minInitialPasswordLength: the password replacing the shipped default
// password has to be at least this long.
const minInitialPasswordLength = 8

// minPasswordLength is a deliberately modest floor - just enough to reject
// an empty or one-character password from the settings "Users" tab, not a
// full password-strength policy.
const minPasswordLength = 4

// createUserRequest is the body of POST /api/v1/users.
type createUserRequest struct {
	Username string `json:"username"`
	Password string `json:"password"`
}

// changePasswordRequest is the body of POST /api/v1/users/{username}/password.
type changePasswordRequest struct {
	Password string `json:"password"`
}

// ListUsers returns every local Linux account the web UI's settings "Users"
// tab lets you manage - see userRepository.ListUsers for which accounts
// qualify. Route access is restricted to session tokens (RequireSessionToken),
// same as the other account-management endpoints below.
func (c Controller) ListUsers() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		userRepo := userRepository.UserRepository{}

		users, err := userRepo.ListUsers()
		if err != nil {
			var errorObject models.Error
			errorObject.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusInternalServerError, errorObject)
			return
		}

		serverutils.ResponseJSON(w, users)
	}
}

// CreateUser creates a new local Linux account - the settings "Users" tab's
// "create user" form. The new account can log in to the web UI immediately
// afterwards, the same as any other local account (see Login above).
func (c Controller) CreateUser() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var errorObject models.Error

		var req createUserRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			errorObject.Message = "Malformed request body."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}

		if req.Username == "" {
			errorObject.Message = "Username is missing."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}
		if !linuxtoolsRepository.ValidUsername(req.Username) {
			errorObject.Message = "Invalid username."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}
		if len(req.Password) < minPasswordLength {
			errorObject.Message = "Password is too short."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}

		userRepo := userRepository.UserRepository{}
		if err := userRepo.CreateUser(req.Username, req.Password); err != nil {
			log.Error(err)
			errorObject.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusInternalServerError, errorObject)
			return
		}

		w.WriteHeader(http.StatusCreated)
	}
}

// ChangeUserPassword sets a new password for the local Linux account named
// by the {username} route var - the settings "Users" tab's per-account
// "change password" action, used both for a user's own password and, since
// this app has no admin/non-admin distinction (any logged-in session can
// already do everything else the settings page offers), for any other
// account's password too.
func (c Controller) ChangeUserPassword() http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var errorObject models.Error

		username := mux.Vars(r)["username"]
		if username == "" {
			errorObject.Message = "Username is missing."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}

		var req changePasswordRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			errorObject.Message = "Malformed request body."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}
		if len(req.Password) < minPasswordLength {
			errorObject.Message = "Password is too short."
			serverutils.RespondWithError(w, http.StatusBadRequest, errorObject)
			return
		}

		userRepo := userRepository.UserRepository{}
		if err := userRepo.ChangePassword(username, req.Password); err != nil {
			log.Error(err)
			errorObject.Message = err.Error()
			serverutils.RespondWithError(w, http.StatusInternalServerError, errorObject)
			return
		}

		w.WriteHeader(http.StatusOK)
	}
}
