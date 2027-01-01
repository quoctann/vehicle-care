package user

import "time"

// testPorts lets one fake stand in for every store the service needs.
type testPorts interface {
	IAccountStore
	ISessionStore
	ITokenStore
}

func newTestService(ports testPorts) *Service {
	return NewService(ports, ports, ports, time.Hour)
}
