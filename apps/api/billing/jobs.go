package billing

import (
	"context"
	"errors"
	"hash/fnv"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	stripe "github.com/stripe/stripe-go/v87"
)

type job struct {
	user, owner, attempt string
	stale, pending       bool
}

// A lease serializes processes without reserving a connection during Stripe I/O.
// Every write checks the owner again in a short transaction.
func (s *Service) acquire(ctx context.Context, user string) (job, error) {
	j := job{user: user}
	// Queue local contenders before they can exhaust the shared database pool.
	gate := s.gate(user)
	select {
	case gate <- struct{}{}:
	case <-ctx.Done():
		return j, ctx.Err()
	}
	defer func() {
		if j.owner == "" {
			<-gate
		}
	}()
	for {
		err := s.db.QueryRow(ctx, `INSERT INTO billing_jobs(user_id,owner,lease_until)
 VALUES($1,gen_random_uuid(),now()+interval '30 seconds')
 ON CONFLICT(user_id) DO UPDATE SET owner=excluded.owner,lease_until=excluded.lease_until
 WHERE billing_jobs.owner IS NULL OR billing_jobs.lease_until<=now()
 RETURNING owner,attempt,pending,coalesce(started_at < now()-interval '23 hours',false)`, user).Scan(&j.owner, &j.attempt, &j.pending, &j.stale)
		if !errors.Is(err, pgx.ErrNoRows) {
			if err != nil {
				j.owner = ""
			}
			return j, err
		}
		select {
		case <-ctx.Done():
			return j, ctx.Err()
		case <-time.After(25 * time.Millisecond):
		}
	}
}

func (s *Service) gate(user string) chan struct{} {
	h := fnv.New32a()
	_, _ = h.Write([]byte(user))
	return s.gates[byte(h.Sum32())]
}

func (s *Service) release(j job) {
	defer func() { <-s.gate(j.user) }()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_, err := s.db.Exec(ctx, "UPDATE billing_jobs SET owner=NULL,lease_until=NULL WHERE user_id=$1 AND owner=$2", j.user, j.owner)
	if err != nil {
		slog.Warn("billing lease release failed")
	}
}

func (s *Service) write(ctx context.Context, j job, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var ok bool
		if err := tx.QueryRow(ctx, "SELECT true FROM billing_jobs WHERE user_id=$1 AND owner=$2 AND lease_until>now() FOR UPDATE", j.user, j.owner).Scan(&ok); err != nil {
			return err
		}
		return fn(tx)
	})
}

var errAmbiguous = errors.New("unresolved Stripe operation")

func (s *Service) recoverCustomer(ctx context.Context, j job, email string) (string, error) {
	for c, err := range s.client.V1Customers.List(ctx, &stripe.CustomerListParams{Email: &email}).All(ctx) {
		if err != nil {
			return "", err
		}
		if c.Metadata["ambar_attempt"] == j.attempt {
			return c.ID, nil
		}
	}
	// Never blindly recreate an unconfirmed customer after key expiry.
	return "", errAmbiguous
}

func (s *Service) recoverSession(ctx context.Context, j job, customer string) (*stripe.CheckoutSession, error) {
	for cs, err := range s.client.V1CheckoutSessions.List(ctx, &stripe.CheckoutSessionListParams{Customer: &customer}).All(ctx) {
		if err != nil {
			return nil, err
		}
		if cs.ClientReferenceID == j.attempt {
			return cs, nil
		}
	}
	return nil, errAmbiguous
}

func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()
	for {
		if err := s.sweep(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("billing sweep failed")
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) sweep(ctx context.Context) error {
	_, err := s.db.Exec(ctx, "DELETE FROM billing_events WHERE processed_at<now()-interval '35 days'")
	if err != nil {
		return err
	}
	rows, err := s.db.Query(ctx, `SELECT user_id FROM billing_jobs WHERE retry_at<=now() AND (owner IS NULL OR lease_until<=now()) ORDER BY retry_at LIMIT 100`)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		call, cancel := context.WithTimeout(ctx, 12*time.Second)
		err := s.reconcile(call, id)
		cancel()
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			slog.Warn("billing reconciliation failed", "user_id", id)
		}
	}
	return nil
}

func (s *Service) reconcile(ctx context.Context, user string) error {
	j, err := s.acquire(ctx, user)
	if err != nil {
		return err
	}
	defer s.release(j)
	var customer, email string
	err = s.db.QueryRow(ctx, `UPDATE billing_jobs j SET retry_at=now()+
 CASE WHEN fast_until>now() THEN interval '30 seconds' ELSE interval '5 minutes' END
 FROM users u
 WHERE j.user_id=u.id AND j.user_id=$1 AND j.owner=$2 AND j.retry_at<=now()
 RETURNING u.email,coalesce((SELECT customer_id FROM billing_accounts WHERE user_id=j.user_id),'')`, user, j.owner).Scan(&email, &customer)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if j.pending {
		_, err = s.checkout(ctx, j, email)
		return err
	}
	if customer == "" {
		return nil
	}
	_, err = s.sync(ctx, j, customer, "")
	return err
}
