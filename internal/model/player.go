package model

import "regexp"

var playerName = regexp.MustCompile(`^[A-Za-z0-9_]{3,16}$`)

// CheckPlayerName checks the name of a player without an account.
func CheckPlayerName(name string) error {
	if !playerName.MatchString(name) {
		return &Error{
			Code: CodeUsage, Message: "the player name is not valid",
			Hint: "Use 3 to 16 characters of A-Z, a-z, 0-9 and _", Entries: nil, Err: nil,
		}
	}
	return nil
}
