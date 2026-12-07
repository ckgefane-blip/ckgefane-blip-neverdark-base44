//go:build windows

// Command nexus-windows-service runs the privileged NEVERDARK NEXUS Windows service.
package main

import (
	"context"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/otsi/neverdark/transport-manager/nexus/winservice"
	"golang.org/x/sys/windows/svc"
)

const serviceName = "NeverdarkNexusService"

type nexusSvc struct {
	ctrl     *winservice.Controller
	ipcAddr  string
}

func (m *nexusSvc) Execute(_ []string, r <-chan svc.ChangeRequest, s chan<- svc.Status) (bool, uint32) {
	const cmdsAccepted = svc.AcceptStop | svc.AcceptShutdown
	s <- svc.Status{State: svc.StartPending}

	srv := &http.Server{Addr: m.ipcAddr, Handler: m.ctrl.Handler()}
	go func() {
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Printf("IPC server error: %v", err)
		}
	}()

	s <- svc.Status{State: svc.Running, Accepts: cmdsAccepted}
	for c := range r {
		switch c.Cmd {
		case svc.Interrogate:
			s <- c.CurrentStatus
		case svc.Stop, svc.Shutdown:
			s <- svc.Status{State: svc.StopPending}
			m.ctrl.Disconnect()
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = srv.Shutdown(ctx)
			cancel()
			return false, 0
		}
	}
	return false, 0
}

func main() {
	ipcAddr := flag.String("ipc-addr", "127.0.0.1:19484", "Loopback IPC listen address")
	foreground := flag.Bool("foreground", false, "Run in foreground instead of Windows SCM")
	flag.Parse()

	enabled := strings.EqualFold(strings.TrimSpace(os.Getenv("NEXUS_WINDOWS_ENABLED")), "true")
	token := strings.TrimSpace(os.Getenv("NEXUS_IPC_TOKEN"))
	ctrl := winservice.NewController(enabled, token, &winservice.WindowsBackend{})

	isInteractive, err := svc.IsAnInteractiveSession()
	if err == nil && !isInteractive && !*foreground {
		if err := svc.Run(serviceName, &nexusSvc{ctrl: ctrl, ipcAddr: *ipcAddr}); err != nil {
			log.Fatalf("svc.Run: %v", err)
		}
		return
	}

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	srv := &http.Server{Addr: *ipcAddr, Handler: ctrl.Handler()}
	go func() {
		<-ctx.Done()
		ctrl.Disconnect()
		_ = srv.Close()
	}()
	log.Printf("nexus-windows-service listening on %s (enabled=%v)", *ipcAddr, enabled)
	if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}
