package zako

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"syscall"
	"time"
)

// ServerOption configures managed server startup. Its zero value is invalid.
type ServerOption struct {
	addr        string
	authorities []string
}

// ListenExternalHTTP selects a literal IP and port for plain HTTP with an explicit
// Host allowlist. Configuration is validated by Run or RunContext before binding.
func ListenExternalHTTP(addr string, allowedAuthorities ...string) ServerOption {
	return ServerOption{addr: addr, authorities: slices.Clone(allowedAuthorities)}
}

// Run starts the managed server and shuts it down on an interrupt or SIGTERM.
func (z *Zako) Run(options ...ServerOption) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return z.RunContext(ctx, options...)
}

// RunContext starts the managed server. Cancellation after startup triggers
// graceful shutdown with a five-second deadline. A clean shutdown returns nil.
func (z *Zako) RunContext(ctx context.Context, options ...ServerOption) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	server, network, err := z.newServer(options)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	listener, err := net.Listen(network, server.Addr)
	if err != nil {
		return fmt.Errorf("zako: listen: %w", err)
	}
	return serveContext(ctx, server, listener, 5*time.Second)
}

func (z *Zako) newServer(options []ServerOption) (*http.Server, string, error) {
	addr := "127.0.0.1:3000"
	network := "tcp4"
	allowed := map[string]struct{}{addr: {}, "localhost:3000": {}}
	switch len(options) {
	case 0:
	case 1:
		option := options[0]
		endpoint, err := netip.ParseAddrPort(option.addr)
		if err != nil || !validIP(endpoint.Addr()) {
			return nil, "", errors.New("zako: listen address must contain a literal IP and explicit port")
		}
		_, port, _ := net.SplitHostPort(option.addr)
		if !validPort(port) {
			return nil, "", errors.New("zako: invalid listen port")
		}
		if len(option.authorities) == 0 {
			return nil, "", errors.New("zako: external HTTP requires allowed authorities")
		}
		addr = option.addr
		if endpoint.Addr().Is6() {
			network = "tcp6"
		}
		allowed = make(map[string]struct{}, len(option.authorities))
		for i, authority := range option.authorities {
			key, ok := authorityKey(authority)
			if !ok {
				return nil, "", fmt.Errorf("zako: invalid allowed authority at index %d", i)
			}
			allowed[key] = struct{}{}
		}
	default:
		return nil, "", errors.New("zako: external listen option may only be specified once")
	}
	return &http.Server{
		Addr:                         addr,
		Handler:                      hostFilter(allowed, z),
		ReadHeaderTimeout:            5 * time.Second,
		ReadTimeout:                  10 * time.Second,
		WriteTimeout:                 10 * time.Second,
		IdleTimeout:                  60 * time.Second,
		MaxHeaderBytes:               1 << 20,
		DisableGeneralOptionsHandler: true,
	}, network, nil
}

func validIP(ip netip.Addr) bool {
	return ip.IsValid() && ip.Zone() == "" && !ip.Is4In6()
}

func validPort(port string) bool {
	number, err := strconv.ParseUint(port, 10, 16)
	return err == nil && number > 0 && strconv.FormatUint(number, 10) == port
}

func serveContext(ctx context.Context, server *http.Server, listener net.Listener, grace time.Duration) error {
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()

	select {
	case err := <-served:
		return errors.Join(fmt.Errorf("zako: serve: %w", err), server.Close())
	case <-ctx.Done():
	}

	// The caller's cancellation starts the drain; it does not cancel requests.
	drain, cancel := context.WithTimeout(context.Background(), grace)
	defer cancel()
	shutdownErr := server.Shutdown(drain)
	if shutdownErr != nil {
		shutdownErr = errors.Join(fmt.Errorf("zako: shutdown: %w", shutdownErr), server.Close())
	}
	if err := <-served; !errors.Is(err, http.ErrServerClosed) {
		return errors.Join(fmt.Errorf("zako: serve: %w", err), shutdownErr)
	}
	return shutdownErr
}
