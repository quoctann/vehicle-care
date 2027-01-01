package httpapi

import (
	"time"

	"github.com/quoctann/vehicle-care/server/internal/application/user"
)

// testUserPorts lets one fake stand in for every store the user service needs.
type testUserPorts interface {
	user.IAccountStore
	user.ISessionStore
	user.ITokenStore
}

func newTestUserService(ports testUserPorts) *user.Service {
	return user.NewService(ports, ports, ports, time.Hour)
}
