package domain

type RideStatus string

const (
	RideRequested      RideStatus = "REQUESTED"
	RideSearching      RideStatus = "SEARCHING"
	RideDriverAssigned RideStatus = "DRIVER_ASSIGNED"
	RideDriverArrived  RideStatus = "DRIVER_ARRIVED"
	RideInProgress     RideStatus = "IN_PROGRESS"
	RideCompleted      RideStatus = "COMPLETED"
	RideCancelled      RideStatus = "CANCELLED"
	RideNoDriverFound  RideStatus = "NO_DRIVER_FOUND"
)

func (s RideStatus) IsTerminal() bool {
	switch s {
	case RideCompleted, RideCancelled, RideNoDriverFound:
		return true
	default:
		return false
	}
}

func (s RideStatus) CanTransitionTo(next RideStatus) bool {
	switch s {
	case RideRequested:
		return next == RideSearching ||
			next == RideCancelled

	case RideSearching:
		return next == RideDriverAssigned ||
			next == RideCancelled ||
			next == RideNoDriverFound

	case RideDriverAssigned:
		return next == RideDriverArrived ||
			next == RideCancelled

	case RideDriverArrived:
		return next == RideInProgress ||
			next == RideCancelled

	case RideInProgress:
		return next == RideCompleted

	default:
		return false
	}
}
