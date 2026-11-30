package lsp

import "os"

// Option configures a Server.
type Option func(*Server)

// WithBeforeExit sets a function that runs before the process exits on an
// exit notification, which ends the process without returning from Run.
// The caller still has to run it when Run returns.
func WithBeforeExit(f func()) Option {
	return func(s *Server) {
		s.beforeExit = f
	}
}

// exit ends the process for an exit notification.
func (s *Server) exit(code int) {
	if s.beforeExit != nil {
		s.beforeExit()
	}
	if s.exitProcess != nil {
		s.exitProcess(code)
		return
	}
	os.Exit(code)
}
