//go:build windows

package main

import (
	"context"

	"golang.org/x/sys/windows/svc"
)

func isWindowsService() (bool, error) {
	return svc.IsWindowsService()
}

// windowsAgentService bridges the Service Control Manager's start/stop
// protocol to run, the agent's own context-cancellable run loop.
type windowsAgentService struct {
	run func(ctx context.Context)
}

func (s *windowsAgentService) Execute(_ []string, r <-chan svc.ChangeRequest, changes chan<- svc.Status) (bool, uint32) {
	changes <- svc.Status{State: svc.StartPending}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		s.run(ctx)
		close(done)
	}()

	changes <- svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}

	for {
		select {
		case req := <-r:
			switch req.Cmd {
			case svc.Interrogate:
				changes <- req.CurrentStatus
			case svc.Stop, svc.Shutdown:
				changes <- svc.Status{State: svc.StopPending}
				cancel()
				<-done
				return false, 0
			}
		case <-done:
			// run returned on its own (shouldn't normally happen while
			// the service is up, but don't hang if it does).
			return false, 0
		}
	}
}

func runAsService(name string, run func(ctx context.Context)) error {
	return svc.Run(name, &windowsAgentService{run: run})
}
