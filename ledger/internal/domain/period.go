package domain

import (
	"fmt"
	"time"
)

func ValidatePeriod(from, to string) error {
	start, startErr := time.Parse(time.DateOnly, from)
	end, endErr := time.Parse(time.DateOnly, to)

	if startErr != nil || endErr != nil ||
		start.Year() < 1 || end.Year() < 1 ||
		start.After(end) {
		return fmt.Errorf(
			"%w: нужны from <= to в формате YYYY-MM-DD",
			ErrInvalidPeriod,
		)
	}

	return nil
}
