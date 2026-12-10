package guiserver

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Options configures a guiserver child process.
type Options struct {
	Binary string   // makemkvcon path
	Env    []string // full environment (HOME decides where settings.conf lives)
	// OnStderr receives makemkvcon's stderr lines; it may run concurrently
	// with the session goroutine.
	OnStderr func(string)
}

// Session is a connected client plus the means to shut its server down.
type Session struct {
	*Client
	shutdown func(wait time.Duration) error
	once     sync.Once
	closeErr error
}

// NewSession pairs a client with a shutdown function that releases the
// transport (close pipes, wait for or kill the server).
func NewSession(c *Client, shutdown func(wait time.Duration) error) *Session {
	return &Session{Client: c, shutdown: shutdown}
}

// Close asks the server to exit, then runs the shutdown function.
func (s *Session) Close(wait time.Duration) error {
	s.once.Do(func() {
		if s.broken == nil {
			s.SetTimeout(wait)
			_ = s.SignalExit()
		}
		s.closeErr = s.shutdown(wait)
	})
	return s.closeErr
}

// Start launches `makemkvcon guiserver A0001+std` and completes the handshake.
func Start(opts Options) (*Session, error) {
	cmd := exec.Command(opts.Binary, "guiserver", ABIVersion+"+std")
	cmd.Env = opts.Env
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}

	var stderrDone sync.WaitGroup
	stderrDone.Add(1)
	go func() {
		defer stderrDone.Done()
		scanner := bufio.NewScanner(stderr)
		for scanner.Scan() {
			if opts.OnStderr != nil {
				opts.OnStderr(scanner.Text())
			}
		}
	}()

	shutdown := func(wait time.Duration) error {
		_ = stdin.Close()
		done := make(chan error, 1)
		go func() { done <- cmd.Wait() }()
		var err error
		select {
		case err = <-done:
		case <-time.After(wait):
			_ = cmd.Process.Kill()
			err = <-done
		}
		stderrDone.Wait()
		return err
	}

	client, err := Connect(stdout, stdin, func() { _ = cmd.Process.Kill() })
	if err != nil {
		_ = cmd.Process.Kill()
		_ = shutdown(time.Second)
		return nil, err
	}
	return NewSession(client, shutdown), nil
}

// Connect performs the A0001+std handshake on an established transport:
// read "A0001:<info>$", skip to the 0xaa sync byte, answer 0xbb.
func Connect(r io.Reader, w io.Writer, abort func()) (*Client, error) {
	if err := handshake(r, w, abort, DefaultTimeout); err != nil {
		return nil, err
	}
	return NewClient(r, w, abort), nil
}

func handshake(r io.Reader, w io.Writer, abort func(), timeout time.Duration) error {
	var timedOut atomic.Bool
	timer := time.AfterFunc(timeout, func() {
		timedOut.Store(true)
		if abort != nil {
			abort()
		}
	})
	defer timer.Stop()
	wrap := func(err error) error {
		if timedOut.Load() {
			err = ErrTimeout
		}
		return fmt.Errorf("guiserver handshake: %w", err)
	}

	one := make([]byte, 1)
	var banner strings.Builder
	for {
		if _, err := io.ReadFull(r, one); err != nil {
			return wrap(err)
		}
		if one[0] == '$' {
			break
		}
		if banner.Len() >= 511 {
			return wrap(errors.New("banner too long"))
		}
		banner.WriteByte(one[0])
	}
	if version, _, _ := strings.Cut(banner.String(), ":"); version != ABIVersion {
		return wrap(fmt.Errorf("unexpected ABI banner %q (want %s)", banner.String(), ABIVersion))
	}
	for one[0] != 0xaa {
		if _, err := io.ReadFull(r, one); err != nil {
			return wrap(err)
		}
	}
	if _, err := w.Write([]byte{0xbb}); err != nil {
		return wrap(err)
	}
	return nil
}
