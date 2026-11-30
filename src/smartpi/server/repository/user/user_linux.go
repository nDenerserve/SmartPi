package userRepository

import (
	"github.com/nDenerserve/SmartPi/models"
	linuxtoolsRepository "github.com/nDenerserve/SmartPi/smartpi/server/repository/linuxtools"
)

// ListUsers returns the local Linux accounts usable to log in to the web UI.
func (u UserRepository) ListUsers() ([]linuxtoolsRepository.LinuxUser, error) {
	return linuxtoolsRepository.ListUsers()
}

// CreateUser creates a new local Linux account with the given password.
func (u UserRepository) CreateUser(username string, password string) error {
	return linuxtoolsRepository.CreateUser(username, password)
}

// ChangePassword sets a new password for an existing local Linux account.
func (u UserRepository) ChangePassword(username string, password string) error {
	_, err := linuxtoolsRepository.ChangePassword(username, password)
	return err
}

// ErrPasswordChangeRequired is ReadUser's error for a correct password that
// has to be changed before the account may log in (see
// linuxtoolsRepository.PasswordChangeRequired).
var ErrPasswordChangeRequired = models.Error{Message: "The password has to be changed before the first login."}

// PasswordState checks username/password without logging in (three-way
// result, see linuxtoolsRepository.CheckUser).
func (u UserRepository) PasswordState(username string, password string) linuxtoolsRepository.PasswordState {
	return linuxtoolsRepository.CheckUser(username, password)
}

func (u UserRepository) ReadUser(username string, password string, user models.User) (models.User, error) {

	switch linuxtoolsRepository.CheckUser(username, password) {
	case linuxtoolsRepository.PasswordValid:
		user.Role = []string{}
		user.Name = username
		user.Password = password
		user.Role, _ = linuxtoolsRepository.GetGroupsFromUser(user.Name)
		user.Exist = true
		return user, nil
	case linuxtoolsRepository.PasswordChangeRequired:
		return user, ErrPasswordChangeRequired
	default:
		var errorObject models.Error
		errorObject.Message = "User does not exist or password wrong."
		return user, errorObject
	}
}
