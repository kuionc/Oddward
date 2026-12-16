// SPDX-License-Identifier: GPL-3.0-or-later
package tajiduo

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"sync"
	"time"
)

const (
	DefaultAccessTTL     = time.Hour
	DefaultRefreshLeeway = 5 * time.Minute
)

type SessionOptions struct {
	Leeway           time.Duration
	InitialAccess    Access
	LifecycleCtx     context.Context
	LockRefresh      func(context.Context) (func(), error)
	Reload           func(context.Context, Grant) (Grant, error)
	Recover          func(context.Context, Grant) (Grant, Access, error)
	PersistRecovered func(expired, recovered Grant) error
}

type Session struct {
	mu       sync.Mutex
	client   *Client
	grant    Grant
	access   Access
	persist  func(Grant) error
	opts     SessionOptions
	flight   *refreshFlight
	terminal error
}

type refreshFlight struct {
	done   chan struct{}
	access Access
	err    error
}

func NewSession(client *Client, grant Grant, persist func(Grant) error) *Session {
	return NewSessionWithOptions(client, grant, persist, SessionOptions{})
}

func NewSessionWithOptions(client *Client, grant Grant, persist func(Grant) error, opts SessionOptions) *Session {
	if opts.LifecycleCtx == nil {
		opts.LifecycleCtx = context.Background()
	}
	if opts.Leeway <= 0 || opts.Leeway >= DefaultAccessTTL {
		opts.Leeway = DefaultRefreshLeeway
	}
	initial := opts.InitialAccess
	opts.InitialAccess = Access{}
	if !validAccess(initial) || initial.DeviceID != grant.DeviceID || initial.CenterUID != grant.CenterUID ||
		initial.LaohuUserID != grant.LaohuUserID || initial.RoleID != grant.RoleID {
		initial = Access{}
	}
	return &Session{client: client, grant: grant, persist: persist, opts: opts, access: initial}
}

func (s *Session) MatchesGrant(saved Grant) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.flight != nil {
		saved.RefreshToken = s.grant.RefreshToken
		saved.DeviceID = s.grant.DeviceID
	}
	return saved == s.grant
}

func (s *Session) CachedAccess() Access {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.terminal != nil || s.flight != nil || s.opts.LifecycleCtx.Err() != nil {
		return Access{}
	}
	return s.cached()
}

func (s *Session) cached() Access {
	if s.client != nil && s.access.Token != "" && s.client.now().Add(s.opts.Leeway).Before(s.access.ExpiresAt) {
		return s.access
	}
	return Access{}
}

func (s *Session) InvalidateAccess(failedToken string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if failedToken == "" || failedToken != s.access.Token {
		return false
	}
	s.access = Access{}
	return true
}

func (s *Session) Access(ctx context.Context) (Access, error) {
	return s.acquire(ctx, false)
}

func (s *Session) RefreshNow(ctx context.Context) error {
	_, err := s.acquire(ctx, true)
	return err
}

func (s *Session) acquire(ctx context.Context, force bool) (Access, error) {
	if err := ctx.Err(); err != nil {
		return Access{}, err
	}
	if s.client == nil {
		return Access{}, ErrInvalidInput
	}
	if err := s.opts.LifecycleCtx.Err(); err != nil {
		return Access{}, err
	}
	s.mu.Lock()
	if s.terminal != nil {
		defer s.mu.Unlock()
		return s.cached(), s.terminal
	}
	flight := s.flight
	if flight == nil {
		if !force {
			if access := s.cached(); access.Token != "" {
				s.mu.Unlock()
				return access, nil
			}
		}
		flight = &refreshFlight{done: make(chan struct{})}
		s.flight = flight
		go s.refresh(flight, s.grant)
	}
	s.mu.Unlock()
	select {
	case <-ctx.Done():
		return Access{}, ctx.Err()
	case <-s.opts.LifecycleCtx.Done():
		return Access{}, s.opts.LifecycleCtx.Err()
	case <-flight.done:
		return flight.access, flight.err
	}
}

func isTerminalSessionError(err error) bool {
	return errors.Is(err, ErrAuthExpired) ||
		errors.Is(err, ErrNeedsRelink) ||
		errors.Is(err, ErrChallengeRequired) ||
		errors.Is(err, ErrIdentityMismatch) ||
		errors.Is(err, ErrNoBoundRole)
}

func (s *Session) refresh(flight *refreshFlight, grant Grant) {
	timeout := 20 * time.Second
	if s.opts.Recover != nil {
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(s.opts.LifecycleCtx, timeout)
	defer cancel()
	next, access, err := s.rotate(ctx, grant)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = Access{}
	if err == nil {
		s.grant = next
		s.access = access
	} else if errors.Is(err, ErrNeedsRelink) && access.Token != "" {
		s.access = access
	}
	if isTerminalSessionError(err) {
		s.terminal = err
	}
	flight.access, flight.err = access, err
	s.flight = nil
	close(flight.done)
}

func (s *Session) rotate(ctx context.Context, grant Grant) (Grant, Access, error) {
	if s.opts.LockRefresh != nil {
		release, err := s.opts.LockRefresh(ctx)
		if err != nil {
			return grant, Access{}, err
		}
		defer release()
	}
	if s.opts.Reload != nil {
		current, err := s.opts.Reload(ctx, grant)
		if err != nil {
			return grant, Access{}, err
		}
		if !validGrant(current) || current.CenterUID != grant.CenterUID ||
			current.LaohuUserID != grant.LaohuUserID || current.RoleID != grant.RoleID {
			return grant, Access{}, ErrIdentityMismatch
		}
		grant = current
		s.mu.Lock()
		s.grant = current
		s.mu.Unlock()
	}
	next, access, err := s.client.Refresh(ctx, grant)
	if err == nil {
		if err := ctx.Err(); err != nil {
			return grant, Access{}, err
		}
		if s.persist == nil || s.persist(next) != nil {
			return next, access, ErrNeedsRelink
		}
		return next, access, nil
	}
	if !errors.Is(err, ErrAuthExpired) || s.opts.Recover == nil {
		return grant, Access{}, err
	}
	recovered, recAccess, recErr := s.opts.Recover(ctx, grant)
	if recErr != nil {
		if errors.Is(recErr, ErrCredentialRejected) {
			return grant, Access{}, ErrAuthExpired
		}
		return grant, Access{}, recErr
	}
	if grant.RoleID == "" {
		return grant, Access{}, ErrNoBoundRole
	}
	if !validGrant(recovered) || !validAccess(recAccess) {
		return grant, Access{}, ErrProtocolChanged
	}
	if recovered.CenterUID != grant.CenterUID || recovered.LaohuUserID != grant.LaohuUserID || recovered.RoleID != grant.RoleID ||
		recAccess.DeviceID != recovered.DeviceID || recAccess.CenterUID != recovered.CenterUID ||
		recAccess.LaohuUserID != recovered.LaohuUserID || recAccess.RoleID != recovered.RoleID {
		return grant, Access{}, ErrIdentityMismatch
	}
	if err := ctx.Err(); err != nil {
		return grant, Access{}, err
	}
	var persistErr error
	switch {
	case s.opts.PersistRecovered != nil:
		persistErr = s.opts.PersistRecovered(grant, recovered)
	case s.persist != nil:
		persistErr = s.persist(recovered)
	default:
		persistErr = ErrNeedsRelink
	}
	if persistErr != nil {
		// Recovery must never claim success when atomic persistence failed.
		return grant, Access{}, ErrNeedsRelink
	}
	return recovered, recAccess, nil
}

func DoRead[Result any](ctx context.Context, session *Session, read func(context.Context, Access) (Result, error)) (Result, error) {
	var zero Result
	var failed string
	for {
		access, err := session.Access(ctx)
		if err != nil {
			return zero, err
		}
		if access.Token == failed {
			session.InvalidateAccess(failed)
			return zero, ErrAuthExpired
		}
		result, err := read(ctx, access)
		if !errors.Is(err, ErrAuthExpired) {
			return result, err
		}
		session.InvalidateAccess(access.Token)
		if failed != "" {
			return zero, err
		}
		failed = access.Token
	}
}

func (s *Session) NeedsRelink() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.terminal != nil
}

func (s *Session) Grant() Grant               { s.mu.Lock(); defer s.mu.Unlock(); return s.grant }
func (s *Session) String() string             { return "tajiduo.Session{redacted}" }
func (s *Session) GoString() string           { return s.String() }
func (s *Session) Format(f fmt.State, v rune) { io.WriteString(f, s.String()) }
func (s *Session) LogValue() slog.Value       { return slog.StringValue(s.String()) }
