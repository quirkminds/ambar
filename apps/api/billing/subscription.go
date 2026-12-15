package billing

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	stripe "github.com/stripe/stripe-go/v87"
)

type subscription struct {
	id, status, price, invoice string
	start, end, access         *time.Time
	cancel                     bool
}

func (sub subscription) subscribed() bool {
	return sub.id != "" && sub.status != "canceled" && sub.status != "incomplete_expired"
}

func instant(seconds int64) *time.Time {
	if seconds <= 0 {
		return nil
	}
	t := time.Unix(seconds, 0).UTC()
	return &t
}

// Match the recurring item, since a subscription can contain several periods.
// An unrelated payment or a proration cannot pay for another month of Plus.
func (s *Service) snapshot(ctx context.Context, sub *stripe.Subscription) (subscription, error) {
	if sub == nil || sub.ID == "" || sub.Status == "" || sub.Items == nil {
		return subscription{}, errAmbiguous
	}
	for _, item := range sub.Items.Data {
		if item == nil || item.Price == nil || item.Price.ID != s.price {
			continue
		}
		if item.ID == "" || item.CurrentPeriodStart <= 0 || item.CurrentPeriodEnd <= item.CurrentPeriodStart {
			return subscription{}, errAmbiguous
		}
		state := subscription{
			id: sub.ID, status: string(sub.Status), price: s.price,
			start: instant(item.CurrentPeriodStart), end: instant(item.CurrentPeriodEnd),
			cancel: sub.CancelAtPeriodEnd,
		}
		inv := sub.LatestInvoice
		if inv == nil || inv.Status != "paid" {
			return state, nil
		}
		if inv.ID == "" || inv.Lines == nil {
			return subscription{}, errAmbiguous
		}
		lines := inv.Lines.Data
		if inv.Lines.HasMore {
			lines = nil
			for line, err := range s.client.V1Invoices.ListLines(ctx, &stripe.InvoiceListLinesParams{Invoice: &inv.ID}).All(ctx) {
				if err != nil {
					return subscription{}, err
				}
				lines = append(lines, line)
			}
		}
		for _, line := range lines {
			if line == nil || line.Parent == nil || line.Period == nil {
				continue
			}
			details := line.Parent.SubscriptionItemDetails
			if details == nil || details.SubscriptionItem != item.ID || details.Proration || line.Period.Start != item.CurrentPeriodStart || line.Period.End <= line.Period.Start {
				continue
			}
			if line.Pricing == nil || line.Pricing.PriceDetails == nil || line.Pricing.PriceDetails.Price == nil || line.Pricing.PriceDetails.Price.ID != s.price {
				continue
			}
			state.invoice = inv.ID
			if sub.Status == "active" {
				state.access = instant(min(line.Period.End, item.CurrentPeriodEnd))
			}
			return state, nil
		}
		return state, nil
	}
	return subscription{}, errAmbiguous
}

func (s *Service) current(ctx context.Context, customer string) (subscription, error) {
	params := &stripe.SubscriptionListParams{Customer: &customer, Price: &s.price, Status: stripe.String("all")}
	params.AddExpand("data.latest_invoice")
	var selected subscription
	for sub, err := range s.client.V1Subscriptions.List(ctx, params).All(ctx) {
		if err != nil {
			return subscription{}, err
		}
		state, err := s.snapshot(ctx, sub)
		if err != nil {
			return subscription{}, err
		}
		// Stripe lists newest first. Prefer a paid subscription over an incomplete
		// attempt, and keep the latest terminal status after cancellation.
		if selected.id == "" || (!selected.subscribed() && state.subscribed()) || state.access != nil {
			selected = state
		}
		if selected.access != nil {
			break
		}
	}
	return selected, nil
}

func (s *Service) sync(ctx context.Context, j job, customer, event string) (bool, error) {
	sub, err := s.current(ctx, customer)
	if err != nil {
		return false, err
	}
	err = s.write(ctx, j, func(tx pgx.Tx) error {
		// A failed renewal may move Stripe's item period forward. Only a paid
		// invoice extends access. Never transfer time between subscriptions.
		var access *time.Time
		err := tx.QueryRow(ctx, `UPDATE billing_accounts SET
 subscription_id=NULLIF($2,''),subscription_status=NULLIF($3,''),price_id=NULLIF($4,''),
 current_period_start=$5,current_period_end=$6,cancel_at_period_end=$7,
 last_synced_at=now(),paid=$8,
 last_paid_invoice_id=COALESCE(NULLIF($9,''), last_paid_invoice_id),
 access_until=CASE
   WHEN $3 IN ('active','past_due') AND subscription_id=$2 AND price_id=$4
     THEN greatest(access_until,$10::timestamptz)
   ELSE $10::timestamptz END
 WHERE customer_id=$1 RETURNING access_until`,
			customer, sub.id, sub.status, sub.price, sub.start, sub.end, sub.cancel && sub.subscribed(), sub.access != nil, sub.invoice, sub.access).Scan(&access)
		if err != nil {
			return err
		}
		if event != "" {
			if _, err = tx.Exec(ctx, "INSERT INTO billing_events(event_id,user_id) VALUES($1,$2)", event, j.user); err != nil {
				return err
			}
		}
		if j.pending && !sub.subscribed() {
			return nil
		}
		// A new Checkout may coexist with a canceled subscription in Stripe's history.
		_, err = tx.Exec(ctx, `UPDATE billing_jobs SET
 pending=false, started_at=NULL,
 attempt=CASE WHEN pending THEN gen_random_uuid() ELSE attempt END,
 checkout_until=CASE WHEN $2 THEN NULL ELSE checkout_until END,
 fast_until=CASE WHEN $2 THEN NULL ELSE fast_until END,
 retry_at=CASE
   WHEN NOT $2 AND checkout_until>now() AND fast_until>now() THEN now()+interval '20 seconds'
   WHEN NOT $2 AND checkout_until>now() THEN now()+interval '5 minutes'
   WHEN $3='incomplete' OR ($3='active' AND $4::timestamptz IS NULL) THEN now()+interval '30 seconds'
   WHEN $3='past_due' OR ($3='active' AND $4<=now()) THEN now()+interval '5 minutes'
   ELSE least(now()+interval '6 hours',$4) END
 WHERE user_id=$1`, j.user, sub.subscribed(), sub.status, access)
		return err
	})
	return sub.subscribed(), err
}

// Refresh only reads an existing customer's subscriptions. A browser return
// cannot supply a customer ID, create a Checkout session or grant access.
func (s *Service) Refresh(ctx context.Context, user string) error {
	var customer string
	err := s.db.QueryRow(ctx, "SELECT customer_id FROM billing_accounts WHERE user_id=$1", user).Scan(&customer)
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
	var due bool
	err = s.db.QueryRow(ctx, `SELECT last_synced_at IS NULL OR last_synced_at<=now()-interval '10 seconds' FROM billing_accounts WHERE user_id=$1 AND customer_id=$2`, user, customer).Scan(&due)
	if err != nil || !due {
		return err
	}
	_, err = s.sync(ctx, j, customer, "")
	return err
}
