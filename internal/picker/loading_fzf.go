//go:build lazy_fzf

package picker

func RunRestoreAnimationWithTheme(
	_ string,
	_ <-chan struct{},
	_ string,
) (bool, error) {
	return false, nil
}
