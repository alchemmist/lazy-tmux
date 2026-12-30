//go:build lazy_fzf

package picker

// RunRestoreAnimationWithTheme skips animation in fzf-only builds.
func RunRestoreAnimationWithTheme(
	_ string,
	_ <-chan struct{},
	_ string,
) (bool, error) {
	return false, nil
}
