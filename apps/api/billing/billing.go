// Package billing links an Ambar account to one Stripe customer.
package billing

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

type Service struct {
	gates                   [256]chan struct{}
	db                      *pgxpool.Pool
	client                  *stripe.Client
	settings, secret, price string
	live                    bool
}

func New(db *pgxpool.Pool, app, key, secret, price string) (*Service, error) {
	if key == "" && secret == "" && price == "" {
		return nil, nil
	}
	live := strings.HasPrefix(key, "sk_live_") || strings.HasPrefix(key, "rk_live_")
	test := strings.HasPrefix(key, "sk_test_") || strings.HasPrefix(key, "rk_test_")
	if (!live && !test) || (live && !strings.HasPrefix(app, "https://")) || !strings.HasPrefix(secret, "whsec_") || !strings.HasPrefix(price, "price_") {
		return nil, errors.New("configure all three Stripe variables together and use HTTPS for live billing")
	}
	// Stripe errors can include customer data. Only Ambar emits request logs.
	backends := stripe.NewBackendsWithConfig(&stripe.BackendConfig{LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull}})
	s := &Service{db: db, client: stripe.NewClient(key, stripe.WithBackends(backends)), settings: app + "/settings", secret: secret, price: price, live: live}
	for i := range s.gates {
		s.gates[i] = make(chan struct{}, 1)
	}
	return s, nil
}

type State struct {
	SubscriptionStatus string     `json:"subscriptionStatus,omitempty"`
	CurrentPeriodStart *time.Time `json:"currentPeriodStart,omitempty"`
	CurrentPeriodEnd   *time.Time `json:"currentPeriodEnd,omitempty"`
	LastSyncedAt       *time.Time `json:"lastSyncedAt,omitempty"`
	AccessUntil        *time.Time `json:"accessUntil,omitempty"`
	Plan               string     `json:"plan"`
	Enabled            bool       `json:"enabled"`
	Subscribed         bool       `json:"subscribed"`
	CancelAtPeriodEnd  bool       `json:"cancelAtPeriodEnd"`
}

func (s *Service) State(ctx context.Context, user string) (State, error) {
	state := State{Plan: "seed", Enabled: s != nil}
	if s == nil {
		return state, nil
	}
	var paid bool
	err := s.db.QueryRow(ctx, `SELECT
 COALESCE(access_until>now(), paid AND last_synced_at IS NULL),
 subscription_id IS NOT NULL AND COALESCE(subscription_status,'') NOT IN ('canceled','incomplete_expired'),
 cancel_at_period_end,COALESCE(subscription_status,''),current_period_start,current_period_end,last_synced_at,access_until
 FROM billing_accounts WHERE user_id=$1`, user).Scan(&paid, &state.Subscribed, &state.CancelAtPeriodEnd, &state.SubscriptionStatus, &state.CurrentPeriodStart, &state.CurrentPeriodEnd, &state.LastSyncedAt, &state.AccessUntil)
	if errors.Is(err, pgx.ErrNoRows) {
		return state, nil
	}
	if err != nil {
		return state, err
	}
	for _, date := range []*time.Time{state.CurrentPeriodStart, state.CurrentPeriodEnd, state.LastSyncedAt, state.AccessUntil} {
		if date != nil {
			*date = date.UTC()
		}
	}
	if paid {
		state.Plan = "plus"
	}
	return state, nil
}

func (s *Service) Portal(ctx context.Context, user string) (string, error) {
	var customer string
	err := s.db.QueryRow(ctx, "SELECT customer_id FROM billing_accounts WHERE user_id=$1", user).Scan(&customer)
	if err != nil {
		return "", err
	}
	return s.portal(ctx, customer)
}

func (s *Service) portal(ctx context.Context, customer string) (string, error) {
	session, err := s.client.V1BillingPortalSessions.Create(ctx, &stripe.BillingPortalSessionCreateParams{Customer: &customer, ReturnURL: &s.settings})
	if err != nil {
		return "", err
	}
	return session.URL, nil
}

func (s *Service) Checkout(ctx context.Context, user, email string) (string, error) {
	j, err := s.acquire(ctx, user)
	if err != nil {
		return "", err
	}
	defer s.release(j)
	return s.checkout(ctx, j, email)
}

func (s *Service) checkout(ctx context.Context, j job, email string) (string, error) {
	var customer, previous string
	err := s.db.QueryRow(ctx, "SELECT customer_id,checkout_id FROM billing_accounts WHERE user_id=$1", j.user).Scan(&customer, &previous)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", err
	}
	if customer == "" {
		if err = s.beginAttempt(ctx, j); err != nil {
			return "", err
		}
		if j.stale {
			customer, err = s.recoverCustomer(ctx, j, email)
		} else {
			params := &stripe.CustomerCreateParams{Email: &email, Metadata: map[string]string{"ambar_attempt": j.attempt}}
			params.SetIdempotencyKey("customer-" + j.user)
			var c *stripe.Customer
			c, err = s.client.V1Customers.Create(ctx, params)
			if err == nil {
				customer = c.ID
			}
		}
		if err != nil {
			return "", err
		}
		if customer == "" {
			return "", errAmbiguous
		}
		err = s.write(ctx, j, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "INSERT INTO billing_accounts(user_id,customer_id) VALUES($1,$2)", j.user, customer)
			if err != nil {
				return err
			}
			_, err = tx.Exec(ctx, "UPDATE billing_jobs SET started_at=NULL WHERE user_id=$1", j.user)
			return err
		})
		if err != nil {
			return "", err
		}
		j.stale = false
		j.pending = true
	}
	var openURL string
	if previous != "" {
		last, err := s.client.V1CheckoutSessions.Retrieve(ctx, previous, nil)
		if err != nil {
			return "", err
		}
		switch last.Status {
		case "open":
			if last.URL == "" {
				return "", errAmbiguous
			}
			openURL = last.URL
		case "complete", "expired":
		default:
			return "", errAmbiguous
		}
	}
	subscribed, err := s.sync(ctx, j, customer, "")
	if err != nil {
		return "", err
	}
	if subscribed {
		return s.portal(ctx, customer)
	}
	if openURL != "" {
		return openURL, nil
	}
	if err = s.beginAttempt(ctx, j); err != nil {
		return "", err
	}
	var session *stripe.CheckoutSession
	if j.stale {
		session, err = s.recoverSession(ctx, j, customer)
	} else {
		params := &stripe.CheckoutSessionCreateParams{
			Customer: &customer, Mode: stripe.String("subscription"),
			IntegrationIdentifier: stripe.String("ambar_plus_jqnvbtxw"),
			AdaptivePricing:       &stripe.CheckoutSessionCreateAdaptivePricingParams{Enabled: stripe.Bool(false)},
			LineItems:             []*stripe.CheckoutSessionCreateLineItemParams{{Price: &s.price, Quantity: stripe.Int64(1)}},
			SuccessURL:            stripe.String(s.settings + "?billing=success"), CancelURL: stripe.String(s.settings + "?billing=cancel"),
		}
		params.ClientReferenceID = &j.attempt
		params.SetIdempotencyKey("checkout-" + j.attempt)
		session, err = s.client.V1CheckoutSessions.Create(ctx, params)
	}
	if err != nil {
		return "", err
	}
	if session.ID == "" {
		return "", errAmbiguous
	}
	err = s.write(ctx, j, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE billing_accounts SET checkout_id=$1 WHERE user_id=$2", session.ID, j.user)
		if err != nil {
			return err
		}
		return finish(ctx, tx, j, instant(session.ExpiresAt))
	})
	if err != nil {
		return "", err
	}
	if session.Status == "expired" || session.Status == "complete" {
		return "", errAmbiguous
	}
	return session.URL, nil
}

func (s *Service) beginAttempt(ctx context.Context, j job) error {
	return s.write(ctx, j, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE billing_jobs SET pending=true,started_at=coalesce(started_at,now()),retry_at=now()+interval '5 minutes' WHERE user_id=$1", j.user)
		return err
	})
}

func finish(ctx context.Context, tx pgx.Tx, j job, expires *time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE billing_jobs SET pending=false,started_at=NULL,attempt=gen_random_uuid(),
 fast_until=now()+interval '15 minutes',checkout_until=coalesce($2::timestamptz,now()+interval '24 hours'),retry_at=now()+interval '20 seconds' WHERE user_id=$1`, j.user, expires)
	return err
}

var ErrInvalid = errors.New("invalid Stripe notification")

func (s *Service) Event(ctx context.Context, body []byte, signature string) error {
	if webhook.ValidatePayload(body, signature, s.secret) != nil {
		return ErrInvalid
	}
	var event struct {
		ID       string
		Type     string
		Livemode bool
		Data     struct{ Object struct{ Customer string } }
	}
	if json.Unmarshal(body, &event) != nil || event.Livemode != s.live || event.Type == "" {
		return ErrInvalid
	}
	switch event.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded", "checkout.session.async_payment_failed",
		"invoice.paid", "invoice.payment_failed", "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted",
		"customer.subscription.paused", "customer.subscription.resumed":
	default:
		return nil
	}
	customer := event.Data.Object.Customer
	if customer == "" {
		return nil
	}
	if event.ID == "" {
		return ErrInvalid
	}
	var user string
	err := s.db.QueryRow(ctx, "SELECT user_id FROM billing_accounts WHERE customer_id=$1 AND NOT EXISTS(SELECT 1 FROM billing_events WHERE event_id=$2)", customer, event.ID).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	j, err := s.acquire(ctx, user)
	if err != nil {
		return err
	}
	defer s.release(j)
	var processed bool
	err = s.db.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM billing_events WHERE event_id=$1)", event.ID).Scan(&processed)
	if err != nil || processed {
		return err
	}
	_, err = s.sync(ctx, j, customer, event.ID)
	return err
}
