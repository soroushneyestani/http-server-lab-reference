// Package labserver runs the loopback HTTP/1.1 laboratory.
package labserver

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"sync"
	"time"
)

// Require the framing policy supplied by the project's Go build overlay.
const _ = http.StrictHTTP1RequestFraming

// Config defines the listener, I/O deadlines, and request resource limits.
type Config struct {
	Address         string
	HeaderTimeout   time.Duration
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	MaxHeaderBytes  int
	MaxHeaderValues int
	MaxBodyBytes    int64
	MaxConnections  int
}

// DefaultConfig returns the laboratory's loopback configuration.
func DefaultConfig() Config {
	return Config{
		Address:         "127.0.0.1:8080",
		HeaderTimeout:   2 * time.Second,
		ReadTimeout:     5 * time.Second,
		WriteTimeout:    5 * time.Second,
		IdleTimeout:     10 * time.Second,
		MaxHeaderBytes:  16 * 1024,
		MaxHeaderValues: 100,
		MaxBodyBytes:    1024 * 1024,
		MaxConnections:  32,
	}
}

func (cfg Config) validate() error {
	host, port, err := net.SplitHostPort(cfg.Address)
	if err != nil {
		return fmt.Errorf("address must have a numeric loopback IP and port: %w", err)
	}
	ip, err := netip.ParseAddr(host)
	if err != nil || (ip != netip.AddrFrom4([4]byte{127, 0, 0, 1}) && ip != netip.IPv6Loopback()) {
		return errors.New("address must use loopback IP 127.0.0.1 or ::1")
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return errors.New("port must be a decimal integer from 0 to 65535")
	}
	for _, field := range []struct {
		name  string
		value time.Duration
	}{
		{"header timeout", cfg.HeaderTimeout},
		{"read timeout", cfg.ReadTimeout},
		{"write timeout", cfg.WriteTimeout},
		{"idle timeout", cfg.IdleTimeout},
	} {
		if field.value < 10*time.Millisecond || field.value > time.Minute {
			return fmt.Errorf("%s must be between 10ms and 1m", field.name)
		}
	}
	if cfg.HeaderTimeout > cfg.ReadTimeout {
		return errors.New("header timeout must be no greater than the read timeout")
	}
	for _, limit := range []struct {
		name    string
		value   int64
		maximum int64
	}{
		{"header bytes", int64(cfg.MaxHeaderBytes), 64 * 1024},
		{"header values", int64(cfg.MaxHeaderValues), 256},
		{"body bytes", cfg.MaxBodyBytes, 1024 * 1024},
		{"connections", int64(cfg.MaxConnections), 64},
	} {
		if limit.value < 1 || limit.value > limit.maximum {
			return fmt.Errorf("%s must be between 1 and %d", limit.name, limit.maximum)
		}
	}
	return nil
}

// Server is a running HTTP/1.1 laboratory and its listener.
type Server struct {
	http *http.Server
	addr net.Addr
	done chan struct{}
	err  error
}

// Start validates the configuration and opens a loopback listener. A non-nil
// TLS configuration must provide a loaded certificate.
func Start(cfg Config, tlsConfig *tls.Config) (*Server, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	if tlsConfig != nil {
		if len(tlsConfig.Certificates) == 0 {
			return nil, errors.New("TLS requires a loaded certificate and key")
		}
		tlsConfig = tlsConfig.Clone()
		if tlsConfig.MinVersion < tls.VersionTLS12 {
			tlsConfig.MinVersion = tls.VersionTLS12
		}
		tlsConfig.NextProtos = []string{"http/1.1"}
	}

	listener, err := net.Listen("tcp", cfg.Address)
	if err != nil {
		return nil, err
	}
	limited := &limitedListener{
		Listener: listener,
		slots:    make(chan struct{}, cfg.MaxConnections),
		closed:   make(chan struct{}),
	}
	protocols := new(http.Protocols)
	protocols.SetHTTP1(true)
	server := &Server{
		http: &http.Server{
			Handler:                      handler{maxBodyBytes: cfg.MaxBodyBytes},
			DisableGeneralOptionsHandler: true,
			ReadHeaderTimeout:            cfg.HeaderTimeout,
			ReadTimeout:                  cfg.ReadTimeout,
			WriteTimeout:                 cfg.WriteTimeout,
			IdleTimeout:                  cfg.IdleTimeout,
			MaxHeaderBytes:               cfg.MaxHeaderBytes,
			MaxHeaderValueCount:          cfg.MaxHeaderValues,
			Protocols:                    protocols,
			TLSConfig:                    tlsConfig,
		},
		addr: listener.Addr(),
		done: make(chan struct{}),
	}
	go func() {
		defer close(server.done)
		defer limited.Close()
		var serveErr error
		if tlsConfig == nil {
			serveErr = server.http.Serve(limited)
		} else {
			serveErr = server.http.ServeTLS(limited, "", "")
		}
		if !errors.Is(serveErr, http.ErrServerClosed) {
			server.err = serveErr
		}
	}()
	return server, nil
}

// Addr returns the bound listener address, including an assigned port.
func (s *Server) Addr() net.Addr { return s.addr }

// Shutdown stops accepting connections and waits for active handlers.
func (s *Server) Shutdown(ctx context.Context) error { return s.http.Shutdown(ctx) }

// Close immediately closes open connections and the listener.
func (s *Server) Close() error { return s.http.Close() }

// Wait waits for the serve loop to exit and reports unexpected failures.
func (s *Server) Wait() error {
	<-s.done
	return s.err
}

type limitedListener struct {
	net.Listener
	slots     chan struct{}
	closed    chan struct{}
	closeOnce sync.Once
	closeErr  error
}

func (l *limitedListener) Accept() (net.Conn, error) {
	select {
	case l.slots <- struct{}{}:
	case <-l.closed:
		return nil, net.ErrClosed
	}
	conn, err := l.Listener.Accept()
	if err != nil {
		<-l.slots
		return nil, err
	}
	return &limitedConn{Conn: conn, slots: l.slots}, nil
}

func (l *limitedListener) Close() error {
	l.closeOnce.Do(func() {
		close(l.closed)
		l.closeErr = l.Listener.Close()
	})
	return l.closeErr
}

type limitedConn struct {
	net.Conn
	slots     chan struct{}
	closeOnce sync.Once
	closeErr  error
}

func (c *limitedConn) Close() error {
	c.closeOnce.Do(func() {
		c.closeErr = c.Conn.Close()
		<-c.slots
	})
	return c.closeErr
}
