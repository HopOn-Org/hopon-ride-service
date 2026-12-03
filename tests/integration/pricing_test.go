package integration_test

import (
	"context"
	"testing"

	"hopon-ride-service/internal/application/usecase"
	"hopon-ride-service/internal/domain"
)

func TestCalculateFare(t *testing.T) {
	service := &usecase.Service{}

	rule := domain.PricingRule{
		VehicleType: "TUK",
		Currency:    "LKR",
		BaseFare: domain.Money{
			Cents: 15000,
		},
		PerKmRate: domain.Money{
			Cents: 6500,
		},
		PerMinuteRate: domain.Money{
			Cents: 500,
		},
		MinimumFare: domain.Money{
			Cents: 25000,
		},
	}

	fare, err := service.CalculateFare(
		context.Background(),
		9200,
		1320,
		rule,
	)
	if err != nil {
		t.Fatal(err)
	}

	// 150 + (9.2 * 65) + (22 * 5) = 858
	expected := int64(85800)

	if fare.Cents != expected {
		t.Fatalf(
			"expected %d cents, got %d",
			expected,
			fare.Cents,
		)
	}
}

func TestMinimumFare(t *testing.T) {
	service := &usecase.Service{}

	rule := domain.PricingRule{
		VehicleType: "TUK",
		Currency:    "LKR",
		BaseFare:    domain.Money{Cents: 10000},
		PerKmRate:   domain.Money{Cents: 1000},
		PerMinuteRate: domain.Money{
			Cents: 100,
		},
		MinimumFare: domain.Money{Cents: 25000},
	}

	fare, err := service.CalculateFare(
		context.Background(),
		1000,
		60,
		rule,
	)
	if err != nil {
		t.Fatal(err)
	}

	if fare.Cents != 25000 {
		t.Fatalf(
			"expected minimum 25000, got %d",
			fare.Cents,
		)
	}
}

func TestRideStateTransitions(t *testing.T) {
	cases := []struct {
		from    domain.RideStatus
		to      domain.RideStatus
		allowed bool
	}{
		{
			domain.RideSearching,
			domain.RideDriverAssigned,
			true,
		},
		{
			domain.RideDriverAssigned,
			domain.RideDriverArrived,
			true,
		},
		{
			domain.RideInProgress,
			domain.RideCompleted,
			true,
		},
		{
			domain.RideCompleted,
			domain.RideSearching,
			false,
		},
		{
			domain.RideRequested,
			domain.RideCompleted,
			false,
		},
	}

	for _, tc := range cases {
		actual := tc.from.CanTransitionTo(tc.to)

		if actual != tc.allowed {
			t.Errorf(
				"%s -> %s: expected %v, got %v",
				tc.from,
				tc.to,
				tc.allowed,
				actual,
			)
		}
	}
}
