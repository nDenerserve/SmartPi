package linuxtoolsRepository

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	osuser "os/user"
	"regexp"
	"strconv"
	"strings"

	"github.com/msteinert/pam"
	"github.com/nDenerserve/SmartPi/smartpi/rootcall"
)

type LinuxUser struct {
	Username string `json:"username"`
	Password string `json:"password"`
	Uid      int    `json:"uid"`
	Gid      int    `json:"gid"`
	Comments string `json:"comments"`
	Home     string `json:"home"`
	Shell    string `json:"shell"`
}

type LinuxGroup struct {
	Groupname string   `json:"groupname"`
	Password  string   `json:"password"`
	Gid       int      `json:"gid"`
	Users     []string `json:"users"`
}

// minHumanUid/maxHumanUid bound the UID range Debian/Raspbian assigns to
// regular (human-created) accounts - below that are system/service accounts
// (root, daemon, the smartpi service account is itself typically >=1000 so
// it is included), at/above that is the nobody/nogroup range. This is the
// same convention useradd itself uses (see /etc/login.defs UID_MIN/UID_MAX).
const minHumanUid = 1000
const maxHumanUid = 59999

// loginShells excludes accounts that exist for a service rather than a
// person (e.g. an account created with --shell /usr/sbin/nologin) from the
// user list shown in the web UI.
var nonLoginShells = map[string]bool{
	"/usr/sbin/nologin": true,
	"/sbin/nologin":     true,
	"/bin/false":        true,
	"/usr/bin/false":    true,
}

// usernameRe mirrors the pattern useradd itself enforces (see NAME_REGEX in
// /etc/adduser.conf / man 8 useradd): a lowercase letter or underscore,
// followed by lowercase letters, digits, underscores or hyphens.
var usernameRe = regexp.MustCompile(`^[a-z_][a-z0-9_-]{0,31}$`)

// ValidUsername reports whether username is an acceptable Linux account name
// for CreateUser - checked here, before ever shelling out to useradd, so a
// malformed name is rejected as a normal validation error rather than as a
// useradd failure.
func ValidUsername(username string) bool {
	return usernameRe.MatchString(username)
}

// ListUsers returns every local, human-usable account from /etc/passwd (see
// minHumanUid/maxHumanUid and nonLoginShells above for what "human-usable"
// excludes). Passwords are never read from /etc/shadow or included here -
// the web UI only ever offers to overwrite a password, never to see one.
func ListUsers() ([]LinuxUser, error) {
	file, err := os.Open("/etc/passwd")
	if err != nil {
		return nil, err
	}
	defer file.Close()

	users := []LinuxUser{}
	scanner := bufio.NewScanner(file)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), ":")
		if len(fields) != 7 {
			continue
		}
		uid, err := strconv.Atoi(fields[2])
		if err != nil || uid < minHumanUid || uid > maxHumanUid {
			continue
		}
		if nonLoginShells[fields[6]] {
			continue
		}
		gid, _ := strconv.Atoi(fields[3])
		users = append(users, LinuxUser{
			Username: fields[0],
			Uid:      uid,
			Gid:      gid,
			Comments: fields[4],
			Home:     fields[5],
			Shell:    fields[6],
		})
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return users, nil
}

// CreateUser creates a new local Linux account with a home directory and a
// login shell, then sets its initial password. smartpiserver runs
// unprivileged (see etc/systemd/system/smartpiserver.service), so both steps
// shell out through sudo - see etc/sudoers.d/smartpi-users for the rule that
// allows exactly this without a password prompt.
func CreateUser(username string, password string) error {
	if !ValidUsername(username) {
		return errors.New("Invalid username.")
	}

	// useradd runs as root in the root helper (package roothelper)
	out, err := rootcall.Command(rootcall.UserAdd, username).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}

	if _, err := ChangePassword(username, password); err != nil {
		return err
	}

	return nil
}

func ChangePassword(user string, newpassword string) (bool, error) {
	// chpasswd reads "user:password" lines: a line break in either value
	// would start a second line and change another account's password
	// (e.g. root's)
	if !ValidUsername(user) {
		return false, errors.New("Invalid username.")
	}
	if strings.ContainsAny(newpassword, "\r\n") {
		return false, errors.New("The password must not contain line breaks.")
	}
	// chpasswd runs as root in the root helper (package roothelper), which
	// checks the account again; the password goes over stdin, never argv
	cmd := rootcall.Command(rootcall.Passwd, user)
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return false, err
	}

	go func() {
		defer stdin.Close()
		io.WriteString(stdin, newpassword+"\n")
	}()

	// chpasswd prints nothing on success - its exit status is the only
	// signal of success or failure, so unlike a typical CombinedOutput()
	// check, out is only used to enrich the error message, never compared
	// against an expected value.
	out, err := cmd.CombinedOutput()
	if err != nil {
		return false, fmt.Errorf("%s: %s", err, strings.TrimSpace(string(out)))
	}

	return true, nil

}

// GetGroupsFromUser returns the names of the groups of a local account
// (primary and supplementary), like `groups`. It reads the account
// database directly instead of running a command, so the name is never
// interpreted by a shell.
func GetGroupsFromUser(username string) ([]string, error) {
	u, err := osuser.Lookup(username)
	if err != nil {
		return nil, err
	}
	gids, err := u.GroupIds()
	if err != nil {
		return nil, err
	}
	groups := make([]string, 0, len(gids))
	for _, gid := range gids {
		if g, err := osuser.LookupGroupId(gid); err == nil {
			groups = append(groups, g.Name)
		}
	}
	return groups, nil
}

// smartpiServerPath is where smartpiserver installs itself (see readme.md's
// install steps) - ValidateUser re-execs this same binary as root via sudo
// to run CheckPassword below, and etc/sudoers.d/smartpi-users scopes that
// sudo rule to exactly this path and argument.
const smartpiServerPath = rootcall.ServerPath

// ValidateUser checks username/password for the Login endpoint - both the
// original "smartpi" account and any account created via the settings
// "Users" tab. It re-execs smartpiserver itself as root
// ("smartpiserver --pam-check", see runPamCheck in smartpi/server/server.go)
// rather than calling CheckPassword directly, because smartpiserver.service
// itself runs unprivileged (see etc/systemd/system/smartpiserver.service):
// PAM's unix_chkpwd helper refuses to check any account's password other
// than the caller's own real uid for a non-root caller, so an in-process
// call here would only ever succeed for the "smartpi" account, silently
// rejecting a correct password for every other account. The username and
// password are passed over stdin, not argv, so they never show up in `ps`.
//
// Username and password travel as two lines, so a line break in either of
// them would shift the lines and check a different account than the one
// the caller passed - both are rejected.
func ValidateUser(username string, password string) bool {
	return CheckUser(username, password) == PasswordValid
}

// PasswordState is the result of a login password check.
type PasswordState int

const (
	// PasswordInvalid: unknown account, wrong password or a locked/expired
	// account.
	PasswordInvalid PasswordState = iota
	// PasswordValid: the password is correct and the account may log in.
	PasswordValid
	// PasswordChangeRequired: the password is correct, but it has to be
	// changed before the account may log in - the state "chage -d 0" puts
	// an account in (see passwordChangeForced). The image ships with this
	// set for the default account, so every device gets its own password
	// on first use.
	PasswordChangeRequired
)

// Exit codes of "smartpiserver --pam-check" (runPamCheck in
// smartpi/server/server.go); any other code means PasswordInvalid.
const (
	PamCheckExitValid          = 0
	PamCheckExitInvalid        = 1
	PamCheckExitChangeRequired = 3
)

// CheckUser is ValidateUser with the three-way result: it also tells a
// correct password that must be changed first (PasswordChangeRequired)
// apart from a wrong one.
func CheckUser(username string, password string) PasswordState {
	if !ValidUsername(username) || strings.ContainsAny(password, "\r\n") {
		return PasswordInvalid
	}
	cmd := exec.Command("sudo", smartpiServerPath, "--pam-check")

	stdin, err := cmd.StdinPipe()
	if err != nil {
		return PasswordInvalid
	}

	go func() {
		defer stdin.Close()
		io.WriteString(stdin, username+"\n"+password+"\n")
	}()

	err = cmd.Run()
	if err == nil {
		return PasswordValid
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) && exitErr.ExitCode() == PamCheckExitChangeRequired {
		return PasswordChangeRequired
	}
	return PasswordInvalid
}

// CheckPassword runs the actual PAM check in the current process - safe to
// call only as root (see ValidateUser above for why), which is exactly what
// runPamCheck in smartpi/server/server.go is re-exec'd as via sudo.
func CheckPassword(username string, password string) bool {
	return CheckPasswordState(username, password) == PasswordValid
}

// CheckPasswordState is CheckPassword with the three-way result (see
// CheckUser). Root only, like CheckPassword.
func CheckPasswordState(username string, password string) PasswordState {
	err := pamAuth("passwd", username, password)
	switch {
	case err == nil:
		return PasswordValid
	case errors.Is(err, errPasswordChangeRequired):
		return PasswordChangeRequired
	}
	return PasswordInvalid
}

// errPasswordChangeRequired: pamAuth's answer for a correct password of an
// account whose password has to be changed first.
var errPasswordChangeRequired = errors.New("password change required")

// shadowPath is a variable so tests can point it at a fixture.
var shadowPath = "/etc/shadow"

// passwordChangeForced reports whether the account's last password change
// date in /etc/shadow (field 3) is 0, the marker "chage -d 0" and
// "passwd -e" set to force a change at the next login. pam_acct_mgmt
// reports this as PAM_NEW_AUTHTOK_REQD, but the PAM binding in use only
// returns a (localised) message text, not the status code, so the marker
// is read directly. Needs root, like the PAM check itself.
func passwordChangeForced(username string) bool {
	f, err := os.Open(shadowPath)
	if err != nil {
		return false
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		fields := strings.Split(scanner.Text(), ":")
		if len(fields) > 2 && fields[0] == username {
			return fields[2] == "0"
		}
	}
	return false
}

func pamAuth(serviceName, userName, passwd string) error {
	t, err := pam.StartFunc(serviceName, userName, func(s pam.Style, msg string) (string, error) {
		switch s {
		case pam.PromptEchoOff:
			return passwd, nil
		case pam.PromptEchoOn, pam.ErrorMsg, pam.TextInfo:
			return "", nil
		}
		return "", errors.New("Unrecognized PAM message style")
	})

	if err != nil {
		return err
	}

	if err = t.Authenticate(0); err != nil {
		return err
	}
	// only after a successful Authenticate, so the answer never tells
	// anything about an account to someone without its password
	if passwordChangeForced(userName) {
		return errPasswordChangeRequired
	}
	if err = t.AcctMgmt(0); err != nil {
		return err
	}
	return nil
}
