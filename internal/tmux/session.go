package tmux

import (
	"errors"
	"fmt"
	"strings"
)

const restoreMarker = "@lazy_tmux_incomplete"

var errInvalidListing = errors.New("invalid session listing")

var ErrIncompleteRestore = errors.New(
	"incomplete restore; inspect the partial session and close it before retrying",
)

// SessionID compares literal names instead of parsing tmux target syntax.
// Only a successful lookup with no match (or no server) means absence.
func (client *Client) SessionID(name string) (string, error) {
	// tmux 3.5a replaces tabs in session listings with underscores. Split only
	// the first two printable separators so names may contain the separator.
	out, err := client.Output(
		"list-sessions",
		"-F",
		"#{session_id}"+fieldSep+"#{"+restoreMarker+"}"+fieldSep+"#{session_name}",
	)
	if err != nil {
		if isNoServerError(err) {
			return "", nil
		}

		return "", err
	}
	if out == "" {
		return "", nil
	}
	for line := range strings.SplitSeq(strings.TrimSuffix(out, "\n"), "\n") {
		sessionID, rest, ok := strings.Cut(line, fieldSep)
		marker, session, valid := strings.Cut(rest, fieldSep)
		if !ok || !valid || !strings.HasPrefix(sessionID, "$") {
			return "", fmt.Errorf("%w: %q", errInvalidListing, line)
		}
		if session == name {
			if marker != "" {
				return sessionID, fmt.Errorf("%q: %w", name, ErrIncompleteRestore)
			}

			return sessionID, nil
		}
	}

	return "", nil
}

func (client *Client) KillSessionID(sessionID string) error {
	_, err := client.Output("kill-session", "-t", sessionID)

	return err
}
