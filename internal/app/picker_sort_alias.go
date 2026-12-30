package app

import (
	"fmt"

	"github.com/alchemmist/lazy-tmux/internal/picker"
)

type PickerSortOptions = picker.SortOptions

func DefaultPickerSortOptions() PickerSortOptions {
	return picker.DefaultSortOptions()
}

func ParsePickerSortOptions(sessionExpr, windowExpr string) (PickerSortOptions, error) {
	opts, err := picker.ParseSortOptions(sessionExpr, windowExpr)
	if err != nil {
		return picker.SortOptions{}, fmt.Errorf("parse sort options: %w", err)
	}

	return opts, nil
}
