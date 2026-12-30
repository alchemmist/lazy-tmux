//go:build lazy_fzf

package picker

import "errors"

var errTUIDisabled = errors.New("TUI picker disabled in fzf-only build")

func ChooseQuickSession(
	[]QuickSession,
	string,
	[]string,
	int,
	func() map[string]bool,
) (string, error) {
	return "", errTUIDisabled
}

func ChooseTargetWithLoader([]WindowSortKey, Actions, string) (Target, error) {
	return Target{}, errTUIDisabled
}
