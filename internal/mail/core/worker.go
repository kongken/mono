package core

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"math/big"
	"sync"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/domain"
	"github.com/kongken/mono/internal/mail/ent/mailbox"
	"github.com/kongken/mono/internal/mail/ent/providerjob"
	"github.com/kongken/mono/internal/mail/provider"
)

const (
	// jobLease is how long a runner owns a job; a runner that died loses it afterwards.
	jobLease = 2 * time.Minute
	// jobTimeout ends one attempt well before its lease, so two runners never overlap.
	jobTimeout = 90 * time.Second
	// maxProvisionAttempts is when provisioning gives up and waits for an administrator (a bit
	// over an hour with the backoff below).
	maxProvisionAttempts = 12
	baseBackoff          = 10 * time.Second
	maxBackoff           = 15 * time.Minute

	// jobBatch jobs are claimed and run at the same time; none waits while its lease runs.
	jobBatch = 4
	// SweepInterval is how often ended orders and due deletions are looked for, and the longest
	// a job waits when nothing wakes the worker.
	SweepInterval = 15 * time.Second
)

// The codes kept in last_error_code.
const (
	codeAddressTaken = "address_taken"
	// codeAddressConflict: Google refuses the address although no account has it.
	codeAddressConflict = "address_conflict"
	// codeMismatch halts a deletion: the account found is not the one this mailbox stands for.
	codeMismatch = "ownership_mismatch"
	// codeUnmanaged halts a deletion as well: the domain is not hosted here any more.
	codeUnmanaged = "unmanaged_domain"
	codeMissing   = "account_missing"
	codePresent   = "still_present"
	codeRefused   = "provider_refused"
	codeBusy      = "busy"
)

// outcome is the result of one attempt.
type outcome struct {
	// retry repeats the job later and keeps code on the mailbox.
	retry bool
	code  string
}

var done = outcome{}

func again(code string) outcome { return outcome{retry: true, code: code} }

// errorCode is what a failed provider call leaves on the record. It names the kind of failure only.
func errorCode(err error) string {
	switch {
	case errors.Is(err, provider.ErrUnmanaged):
		return codeUnmanaged
	case errors.Is(err, provider.ErrUnauthorized):
		return "provider_unauthorized"
	case errors.Is(err, provider.ErrInvalid):
		return codeRefused
	case errors.Is(err, provider.ErrConflict):
		return codeAddressConflict
	case errors.Is(err, provider.ErrNotFound):
		return codeMissing
	case errors.Is(err, provider.ErrNotReady):
		return "provider_not_ready"
	case errors.Is(err, provider.ErrTemporary):
		return "provider_unavailable"
	}
	return "internal"
}

// Run sweeps and works off the queue until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(SweepInterval)
	defer ticker.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			slog.Error("mail: worker pass failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// Tick does one pass: ended orders, due deletions, purchases nobody paid for, then every due job, those the jobs themselves
// ask for included. A job that has to be repeated is due later, so the loop ends.
func (s *Service) Tick(ctx context.Context) error {
	if _, err := s.ExpireDue(ctx); err != nil {
		return err
	}
	if _, err := s.DeleteDue(ctx); err != nil {
		return err
	}
	if _, err := s.CloseUnpaid(ctx); err != nil {
		return err
	}
	for {
		n, err := s.RunJobs(ctx)
		if err != nil || n == 0 {
			return err
		}
	}
}

// RunJobs claims a batch of due jobs and runs them. It returns how many it claimed.
func (s *Service) RunJobs(ctx context.Context) (int, error) {
	var jobs []*ent.ProviderJob
	err := s.tx(ctx, func(tx *ent.Tx) error {
		now := s.time()
		var err error
		jobs, err = tx.ProviderJob.Query().Where(providerjob.NextRunAtLTE(now), providerjob.Or(providerjob.LeaseUntilIsNil(), providerjob.LeaseUntilLT(now))).
			Order(ent.Asc(providerjob.FieldNextRunAt)).Limit(jobBatch).ForUpdate(sql.WithLockAction(sql.SkipLocked)).All(ctx)
		if err != nil || len(jobs) == 0 {
			return err
		}
		ids := make([]string, len(jobs))
		for i, j := range jobs {
			ids[i] = j.ID
		}
		return tx.ProviderJob.Update().Where(providerjob.IDIn(ids...)).SetLeaseUntil(now.Add(jobLease)).Exec(ctx)
	})
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Go(func() { s.runJob(ctx, j) })
	}
	wg.Wait()
	return len(jobs), nil
}

func (s *Service) runJob(ctx context.Context, j *ent.ProviderJob) {
	attempt, cancel := context.WithTimeout(ctx, jobTimeout)
	defer cancel()
	out, err := s.attempt(attempt, j)
	if err != nil {
		// The database, not Google, failed: the job is repeated as it is.
		slog.Error("mail: job failed", "job", j.ID, "action", j.Action, "target", j.TargetID, "error", err)
		out = again("internal")
	}
	record, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if err = s.finish(record, j, out); err != nil {
		slog.Error("mail: job result not recorded; it runs again after its lease", "job", j.ID, "error", err)
	}
}

func (s *Service) attempt(ctx context.Context, j *ent.ProviderJob) (outcome, error) {
	if j.TargetKind == providerjob.TargetKindDomain {
		return s.attemptDomain(ctx, j)
	}
	m, err := s.db.Mailbox.Get(ctx, j.TargetID)
	if ent.IsNotFound(err) {
		return done, nil
	}
	if err != nil {
		return done, err
	}
	switch j.Action {
	case providerjob.ActionProvision:
		out, err := s.provision(ctx, m)
		if err == nil && out == again(codeAddressConflict) && j.Attempts+1 >= maxProvisionAttempts {
			// Google has said so for more than an hour: a group or an alias holds the address.
			return done, s.giveUp(ctx, m.ID, codeAddressConflict)
		}
		return out, err
	case providerjob.ActionSync:
		return s.sync(ctx, m)
	default:
		return s.remove(ctx, m)
	}
}

func backoff(attempts int) time.Duration { return min(baseBackoff<<min(attempts-1, 10), maxBackoff) }

// finish removes a finished job, or schedules the next attempt. A job that was requested again
// while it ran stays and runs at once.
func (s *Service) finish(ctx context.Context, j *ent.ProviderJob, out outcome) error {
	return s.tx(ctx, func(tx *ent.Tx) error {
		cur, err := tx.ProviderJob.Query().Where(providerjob.ID(j.ID)).ForUpdate().Only(ctx)
		if ent.IsNotFound(err) {
			return nil
		}
		if err != nil {
			return err
		}
		if cur.Generation != j.Generation {
			return tx.ProviderJob.UpdateOneID(j.ID).ClearLeaseUntil().Exec(ctx)
		}
		if !out.retry {
			return tx.ProviderJob.DeleteOneID(j.ID).Exec(ctx)
		}
		attempts := cur.Attempts + 1
		isDomain := j.TargetKind == providerjob.TargetKindDomain
		if j.Action == providerjob.ActionProvision && attempts >= maxProvisionAttempts {
			fail := s.failProvision
			if isDomain {
				fail = s.failDomain
			}
			if err = fail(ctx, tx, j.TargetID, out.code); err != nil {
				return err
			}
			return tx.ProviderJob.DeleteOneID(j.ID).Exec(ctx)
		}
		slog.Warn("mail: provider job will be repeated", "job", j.ID, "action", j.Action, "target", j.TargetID, "attempts", attempts, "code", out.code)
		if isDomain {
			err = tx.Domain.Update().Where(domain.ID(j.TargetID)).SetLastErrorCode(out.code).Exec(ctx)
		} else {
			err = tx.Mailbox.Update().Where(mailbox.ID(j.TargetID)).SetLastErrorCode(out.code).Exec(ctx)
		}
		if err != nil {
			return err
		}
		return tx.ProviderJob.UpdateOneID(j.ID).SetAttempts(attempts).SetLastErrorCode(out.code).
			SetNextRunAt(s.time().Add(backoff(attempts))).ClearLeaseUntil().Exec(ctx)
	})
}

func account(m *ent.Mailbox) provider.Account {
	return provider.Account{Email: m.Email, ProviderID: m.ProviderUserID}
}

// created reports whether u is the account this service made for m: the marker was written when
// it was created and holds the mailbox ID.
func created(m *ent.Mailbox, u provider.User) bool {
	return u.ProviderID != "" && u.Marker == m.ID && u.Email == m.Email
}

// matches reports whether u is still the account on the record of m.
func matches(m *ent.Mailbox, u provider.User) bool {
	return u.ProviderID == m.ProviderUserID && u.Email == m.Email
}

const passwordAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZabcdefghijkmnopqrstuvwxyz23456789-_.+=!"

// initialPassword makes the password an account starts with. Nobody ever sees it: the owner sets
// their own before the first sign-in.
func initialPassword() (string, error) {
	b := make([]byte, 40)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(passwordAlphabet))))
		if err != nil {
			return "", err
		}
		b[i] = passwordAlphabet[n.Int64()]
	}
	return string(b), nil
}

// provision makes sure the Workspace account of a mailbox exists. It looks before it creates: an
// account with this mailbox's marker is its own from an attempt whose answer was lost, any other
// account on the address belongs to somebody else and is left exactly as it is.
func (s *Service) provision(ctx context.Context, m *ent.Mailbox) (outcome, error) {
	if m.Status != mailbox.StatusProvisioning {
		return done, nil
	}
	byAddress := provider.Account{Email: m.Email}
	u, err := s.dir.GetUser(ctx, byAddress)
	if errors.Is(err, provider.ErrNotFound) {
		password, perr := initialPassword()
		if perr != nil {
			return done, perr
		}
		u, err = s.dir.CreateUser(ctx, provider.NewUser{Email: m.Email, GivenName: m.GivenName, FamilyName: m.FamilyName, Password: password, Marker: m.ID})
		if errors.Is(err, provider.ErrConflict) {
			// Taken between the look and the creation, or held by a group or an alias.
			if u, err = s.dir.GetUser(ctx, byAddress); errors.Is(err, provider.ErrNotFound) {
				return again(codeAddressConflict), nil
			}
		}
	}
	switch {
	case errors.Is(err, provider.ErrUnmanaged), errors.Is(err, provider.ErrInvalid):
		return done, s.giveUp(ctx, m.ID, errorCode(err))
	case err != nil:
		return again(errorCode(err)), nil
	case !created(m, u):
		return done, s.giveUp(ctx, m.ID, codeAddressTaken)
	}
	return done, s.tx(ctx, func(tx *ent.Tx) error {
		cur, err := tx.Mailbox.Query().Where(mailbox.ID(m.ID)).ForUpdate().Only(ctx)
		if err != nil {
			return err
		}
		up := tx.Mailbox.UpdateOneID(m.ID).SetProviderUserID(u.ProviderID)
		if cur.Status != mailbox.StatusProvisioning {
			// The owner closed their account while the account was being made: it must be
			// suspended, and later deleted, like any other.
			if err = up.Exec(ctx); err != nil {
				return err
			}
			return s.syncMailbox(ctx, tx, m.ID)
		}
		if err = up.SetStatus(mailbox.StatusActive).SetLastErrorCode("").AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		if m.DomainID != nil {
			// The domain may have been suspended while the account was being made.
			if err = s.syncMailbox(ctx, tx, m.ID); err != nil {
				return err
			}
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), system, "mailbox.provision", mailboxTarget(m.ID), "ok")
	})
}

// giveUp ends the attempts to make an account. When the address is not to be had, what was paid for it
// is rejected and refunded; for any other reason an administrator decides.
func (s *Service) giveUp(ctx context.Context, id, code string) error {
	return s.tx(ctx, func(tx *ent.Tx) error {
		// The order is locked first, as everywhere: a mailbox that was paid for is ended with it.
		_, o, err := lockMailbox(ctx, tx, id)
		if err != nil {
			return err
		}
		if err = s.failProvision(ctx, tx, id, code); err != nil || (code != codeAddressTaken && code != codeAddressConflict) {
			return err
		}
		return s.undeliverable(ctx, tx, o, id, codeAddressTaken)
	})
}

func (s *Service) failProvision(ctx context.Context, tx *ent.Tx, id, code string) error {
	n, err := tx.Mailbox.Update().Where(mailbox.ID(id), mailbox.StatusEQ(mailbox.StatusProvisioning)).
		SetStatus(mailbox.StatusFailed).SetLastErrorCode(code).AddRevision(1).Save(ctx)
	if err != nil || n == 0 {
		return err
	}
	slog.Error("mail: provisioning failed", "mailbox", id, "code", code)
	return writeAudit(ctx, tx.AuditLog, s.time(), system, "mailbox.provision", mailboxTarget(id), code)
}

// adoptCreated finds the account of a mailbox whose creation was never confirmed. It returns
// false when there is none of its own.
func (s *Service) adoptCreated(ctx context.Context, m *ent.Mailbox) (bool, error) {
	u, err := s.dir.GetUser(ctx, provider.Account{Email: m.Email})
	if errors.Is(err, provider.ErrNotFound) || (err == nil && !created(m, u)) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err = s.db.Mailbox.UpdateOneID(m.ID).SetProviderUserID(u.ProviderID).Exec(ctx); err != nil {
		return false, err
	}
	m.ProviderUserID = u.ProviderID
	return true, nil
}

// wanted reports whether the Workspace account should be usable.
func (s *Service) wanted(ctx context.Context, m *ent.Mailbox) (bool, error) {
	if m.Status != mailbox.StatusActive {
		return false, nil
	}
	cur, err := s.db.Mailbox.Query().Where(mailbox.ID(m.ID)).WithOrder().WithOwnDomain().Only(ctx)
	if err != nil {
		return false, err
	}
	return EffectiveStatus(cur, s.time()) == mailbox.StatusActive, nil
}

// sync brings the suspended flag of the account to what the current state of the mailbox asks
// for, so it does not matter in which order changes reach it.
func (s *Service) sync(ctx context.Context, m *ent.Mailbox) (outcome, error) {
	switch m.Status {
	case mailbox.StatusProvisioning, mailbox.StatusFailed, mailbox.StatusDeleted:
		return done, nil
	}
	if m.ProviderUserID == "" {
		if own, err := s.adoptCreated(ctx, m); err != nil {
			return again(errorCode(err)), nil
		} else if !own {
			return done, nil
		}
	}
	u, err := s.dir.GetUser(ctx, account(m))
	switch {
	case errors.Is(err, provider.ErrNotFound) && m.Status == mailbox.StatusCancelled:
		return done, nil
	case err != nil:
		return again(errorCode(err)), nil
	case !matches(m, u):
		// Renamed in Workspace, possibly to a domain this service must not touch.
		slog.Error("mail: the account does not match its mailbox; it was not changed", "mailbox", m.ID)
		return again(codeMismatch), nil
	}
	active, err := s.wanted(ctx, m)
	if err != nil {
		return done, err
	}
	if u.Suspended == active {
		if err = s.dir.SetSuspended(ctx, account(m), !active); err != nil {
			return again(errorCode(err)), nil
		}
	}
	return done, s.db.Mailbox.Update().Where(mailbox.ID(m.ID), mailbox.LastErrorCodeNEQ("")).SetLastErrorCode("").Exec(ctx)
}

// remove deletes the Workspace account of a cancelled mailbox and frees its address. Right
// before deleting it compares the account with the record once more; any difference halts the
// deletion and raises an alert.
func (s *Service) remove(ctx context.Context, m *ent.Mailbox) (outcome, error) {
	if m.Status != mailbox.StatusCancelled || !m.AutoDelete || m.DeleteAfter == nil || m.DeleteAfter.After(s.time()) {
		return done, nil
	}
	if m.ProviderUserID == "" {
		own, err := s.adoptCreated(ctx, m)
		if err != nil {
			return again(errorCode(err)), nil
		}
		if !own {
			// There never was an account of ours; whoever holds the address keeps it.
			return done, s.release(ctx, m.ID)
		}
	}
	u, err := s.dir.GetUser(ctx, account(m))
	switch {
	case errors.Is(err, provider.ErrNotFound):
		// Gone already: by an earlier attempt, or by hand. An account that now sits on the
		// address is another one.
		if _, err = s.dir.GetUser(ctx, provider.Account{Email: m.Email}); err == nil {
			return done, s.halt(ctx, m.ID, codeMismatch)
		} else if !errors.Is(err, provider.ErrNotFound) {
			return again(errorCode(err)), nil
		}
		return done, s.release(ctx, m.ID)
	case errors.Is(err, provider.ErrUnmanaged):
		return done, s.halt(ctx, m.ID, codeUnmanaged)
	case err != nil:
		return again(errorCode(err)), nil
	case !matches(m, u):
		return done, s.halt(ctx, m.ID, codeMismatch)
	}
	if err = s.dir.DeleteUser(ctx, account(m)); err != nil && !errors.Is(err, provider.ErrNotFound) {
		return again(errorCode(err)), nil
	}
	// The address is freed only when Workspace confirms the account is gone.
	if _, err = s.dir.GetUser(ctx, account(m)); err == nil {
		return again(codePresent), nil
	} else if !errors.Is(err, provider.ErrNotFound) {
		return again(errorCode(err)), nil
	}
	return done, s.release(ctx, m.ID)
}

// halt stops a deletion until an administrator confirms again.
func (s *Service) halt(ctx context.Context, id, code string) error {
	slog.Error("mail: ALERT the account does not match its mailbox; the deletion was halted", "mailbox", id, "code", code)
	return s.tx(ctx, func(tx *ent.Tx) error {
		if err := tx.Mailbox.UpdateOneID(id).SetLastErrorCode(code).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), system, "mailbox.delete", mailboxTarget(id), code)
	})
}

func (s *Service) release(ctx context.Context, id string) error {
	return s.tx(ctx, func(tx *ent.Tx) error {
		now := s.time()
		if err := tx.Mailbox.UpdateOneID(id).SetStatus(mailbox.StatusDeleted).SetReleasedAt(now).SetGivenName("").SetFamilyName("").
			SetLastErrorCode("").AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, now, system, "mailbox.delete", mailboxTarget(id), "ok")
	})
}
