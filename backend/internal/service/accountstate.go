package service

import (
	"errors"
	"fmt"

	"github.com/agriconnect/backend/internal/models"
)

// An account is in one of these states. The stored value is Status, except that "active" is stored as "approved" (renaming it would
// touch every check in the code and both apps) and "invited" is an approved account that has not chosen its password yet.
//
//	invited   -> (accepts the invitation) -> active; or revoked (the unused account is deleted)
//	pending   -> active | rejected          (a self-registration waits for a decision)
//	active    -> suspended | deactivated
//	suspended -> active | rejected | deactivated
//	rejected  -> (final)
//	deactivated -> active                   (reactivation)
const (
	StateInvited     = "invited"
	StatePending     = "pending"
	StateActive      = "active"
	StateRejected    = "rejected"
	StateSuspended   = "suspended"
	StateDeactivated = "deactivated"
)

// AccountState is the state of u in the vocabulary above.
func AccountState(u *models.User) string {
	switch u.Status {
	case models.StatusApproved:
		if u.MustSetPassword {
			return StateInvited
		}
		return StateActive
	case models.StatusPending:
		return StatePending
	case models.StatusRejected:
		return StateRejected
	case models.StatusSuspended:
		return StateSuspended
	case models.StatusDeactivated:
		return StateDeactivated
	}
	return u.Status
}

// allowedTransitions is the one table of which stored status may move to which. Moving an account is always a conditional update on
// the status it was loaded with (UserRepository.TransitionStatus), so two requests at once cannot both apply.
var allowedTransitions = map[string][]string{
	models.StatusPending:     {models.StatusApproved, models.StatusRejected},
	models.StatusApproved:    {models.StatusSuspended, models.StatusDeactivated},
	models.StatusSuspended:   {models.StatusApproved, models.StatusRejected, models.StatusDeactivated},
	models.StatusDeactivated: {models.StatusApproved},
}

func transitionAllowed(from, to string) bool {
	for _, t := range allowedTransitions[from] {
		if t == to {
			return true
		}
	}
	return false
}

// ErrStatusChanged is returned when the account's status changed between loading it and applying the change (someone else was first).
var ErrStatusChanged = errors.New("this account was just changed by someone else; reload and check its status")

// transitionError explains a refused transition in the words the people deciding on accounts have always seen.
func transitionError(from, to string) error {
	switch to {
	case models.StatusApproved:
		if from == models.StatusDeactivated {
			return nil
		}
		return fmt.Errorf("cannot approve an account with status '%s'", from)
	case models.StatusRejected:
		if from == models.StatusApproved {
			return errors.New("approved accounts cannot be rejected directly — suspend the account first")
		}
		if from == models.StatusRejected {
			return errors.New("account is already rejected")
		}
		return fmt.Errorf("cannot reject an account with status '%s'", from)
	case models.StatusSuspended:
		return fmt.Errorf("only approved accounts can be suspended (current status: '%s')", from)
	case models.StatusDeactivated:
		return fmt.Errorf("cannot deactivate an account with status '%s'", from)
	}
	return fmt.Errorf("unknown target status: %s", to)
}
