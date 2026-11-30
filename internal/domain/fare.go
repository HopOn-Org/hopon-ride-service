package domain

import (
	"fmt"
)

type Money struct {
	Cents int64
}

func (m Money) String() string {
	return fmt.Sprintf(
		"%d.%02d",
		m.Cents/100,
		m.Cents%100,
	)
}

func (m Money) Validate() error {
	if m.Cents < 0 {
		return ErrInvalidInput
	}
	return nil
}

type FareBreakdown struct {
	BaseFare       Money
	DistanceCharge Money
	TimeCharge     Money
	MinimumFare    Money
	Total          Money
}
