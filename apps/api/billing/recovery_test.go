package billing

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"sync/atomic"
	"testing"
	"time"

	"ambar/api/migrations"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

func TestRecovery(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	_ = godotenv.Load("../.env.local")
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	// One connection also catches accidental pool dependencies during network I/O.
	cfg.MaxConns = 1
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	check(migrations.Up(ctx, db))
	var user string
	check(db.QueryRow(ctx, "INSERT INTO users(email) VALUES(gen_random_uuid()::text || '@example.com') RETURNING id").Scan(&user))
	defer db.Exec(ctx, "DELETE FROM users WHERE id=$1", user)
	executeSQL := func(sql string) { t.Helper(); _, err := db.Exec(ctx, sql, user); check(err) }
	var customers, posts, reads atomic.Int32
	accepted := make(chan struct{})
	var key, attempt atomic.Value
	var paid atomic.Bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if db.Stat().AcquiredConns() != 0 {
			t.Error("connection held during Stripe I/O")
		}
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/customers":
			if customers.Add(1) == 1 {
				attempt.Store(r.FormValue("metadata[ambar_attempt]"))
				close(accepted)
				select {
				case <-r.Context().Done():
				case <-time.After(12 * time.Second):
				}
				return
			}
			t.Error("duplicated customer")
		case "GET /v1/customers":
			fmt.Fprintf(w, `{"object":"list","data":[{"id":"cus_%s","metadata":{"ambar_attempt":%q}}]}`, user, attempt.Load())
		case "GET /v1/subscriptions":
			reads.Add(1)
			if paid.Load() {
				fmt.Fprintf(w, `{"object":"list","data":[%s]}`, paidFixture("price_fixture"))
			} else {
				fmt.Fprint(w, `{"object":"list","data":[]}`)
			}
		case "POST /v1/checkout/sessions":
			switch posts.Add(1) {
			case 1:
				key.Store(r.Header.Get("Idempotency-Key"))
				attempt.Store(r.FormValue("client_reference_id"))
				fmt.Fprint(w, `{"id":`)
				return
			case 2:
				if key.Load() != r.Header.Get("Idempotency-Key") || attempt.Load() != r.FormValue("client_reference_id") {
					t.Error("changed attempt")
				}
				// Simulate process loss after Stripe accepts the write.
				if _, err := db.Exec(ctx, "UPDATE billing_jobs SET lease_until=now()-interval '1 minute' WHERE user_id=$1", user); err != nil {
					t.Error(err)
				}
			default:
				t.Error("blind retry after expiry")
			}
			fmt.Fprint(w, `{"id":"cs_saved","url":"https://checkout.stripe.com/saved"}`)
		case "GET /v1/checkout/sessions":
			fmt.Fprintf(w, `{"object":"list","data":[{"id":"cs_saved","status":"open","client_reference_id":%q,"url":"https://checkout.stripe.com/saved"}]}`, attempt.Load())
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	restart := func() *Service {
		s, err := New(db, "http://localhost", "rk_test_fixture", "whsec_fixture", "price_fixture")
		check(err)
		s.client = stripe.NewClient("rk_test_fixture", stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: &server.URL, MaxNetworkRetries: stripe.Int64(0)})))
		return s
	}
	age := func() {
		executeSQL("UPDATE billing_jobs SET started_at=now()-interval '25 hours',retry_at=now() WHERE user_id=$1")
	}
	// Kill a separate process while the remote customer exists but the reply is outstanding.
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestInterruptedCheckout$")
	cmd.Env = append(os.Environ(), "AMBAR_TEST_USER="+user, "AMBAR_TEST_SERVER="+server.URL)
	check(cmd.Start())
	defer cmd.Process.Kill()
	select {
	case <-accepted:
	case <-time.After(10 * time.Second):
		t.Fatal("child did not reach Stripe")
	}
	check(cmd.Process.Kill())
	_ = cmd.Wait()
	executeSQL("UPDATE billing_jobs SET lease_until=now()-interval '1 second' WHERE user_id=$1")
	age()
	for i := range 2 {
		if _, err := restart().Checkout(ctx, user, "example@example.com"); err == nil {
			t.Fatalf("failure %d ignored", i)
		}
	}
	age()
	s := restart()
	check(s.reconcile(ctx, user))
	var id string
	check(db.QueryRow(ctx, "SELECT checkout_id FROM billing_accounts WHERE user_id=$1", user).Scan(&id))
	if id != "cs_saved" || posts.Load() != 2 || customers.Load() != 1 {
		t.Fatal("failed to recover original session")
	}
	var fast bool
	check(db.QueryRow(ctx, "SELECT retry_at<=now()+interval '20 seconds' AND NOT pending FROM billing_jobs WHERE user_id=$1", user).Scan(&fast))
	if !fast {
		t.Fatal("checkout not scheduled for prompt confirmation")
	}
	executeSQL("UPDATE billing_jobs SET retry_at=now() WHERE user_id=$1")
	check(s.reconcile(ctx, user))
	check(db.QueryRow(ctx, "SELECT retry_at<=now()+interval '20 seconds' AND fast_until>now() FROM billing_jobs WHERE user_id=$1", user).Scan(&fast))
	if !fast {
		t.Fatal("unconfirmed checkout lost its fast schedule")
	}
	paid.Store(true)
	executeSQL("UPDATE billing_jobs SET retry_at=now() WHERE user_id=$1")
	check(s.reconcile(ctx, user))
	state, err := s.State(ctx, user)
	check(err)
	if state.Plan != "plus" || state.AccessUntil == nil || state.CurrentPeriodEnd == nil || !state.CurrentPeriodEnd.Equal(*state.AccessUntil) {
		t.Fatal("missed payment not repaired")
	}
	beforeRefresh := reads.Load()
	check(s.Refresh(ctx, user))
	if reads.Load() != beforeRefresh {
		t.Fatal("recent state was fetched again")
	}
	executeSQL("UPDATE billing_accounts SET last_synced_at=now()-interval '11 seconds' WHERE user_id=$1")
	check(s.Refresh(ctx, user))
	if reads.Load() != beforeRefresh+1 {
		t.Fatal("refresh did not read Stripe")
	}
	check(db.QueryRow(ctx, "SELECT retry_at=access_until AND checkout_until IS NULL AND fast_until IS NULL FROM billing_jobs JOIN billing_accounts USING(user_id) WHERE user_id=$1", user).Scan(&fast))
	if !fast {
		t.Fatal("paid subscription kept fast schedule")
	}
	e := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Secret: s.secret, Payload: fmt.Appendf(nil, `{"id":"evt_%s","type":"invoice.paid","data":{"object":{"customer":"cus_%s"}}}`, user, user)})
	before := reads.Load()
	check(s.Event(ctx, e.Payload, e.Header))
	check(restart().Event(ctx, e.Payload, e.Header))
	if reads.Load() != before+1 {
		t.Fatal("duplicate processed after restart")
	}
	// A deferred constraint fails at commit, after both writes ran.
	j, err := s.acquire(ctx, user)
	check(err)
	defer s.release(j)
	err = s.write(ctx, j, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, "UPDATE billing_accounts SET paid=false WHERE user_id=$1", user)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, "INSERT INTO billing_events(event_id,user_id) VALUES('rollback-'||$1::text,$1::text::uuid)", user)
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `CREATE TEMP TABLE fail_commit(id int UNIQUE DEFERRABLE INITIALLY DEFERRED) ON COMMIT DROP; INSERT INTO fail_commit VALUES(1),(1)`)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Fatalf("expected deferred constraint failure: %v", err)
	}
	var intact bool
	check(db.QueryRow(ctx, "SELECT paid AND NOT EXISTS(SELECT 1 FROM billing_events WHERE event_id='rollback-'||$1::text) FROM billing_accounts WHERE user_id=$1::text::uuid", user).Scan(&intact))
	if !intact {
		t.Fatal("partial commit")
	}
}

func TestInterruptedCheckout(t *testing.T) {
	user := os.Getenv("AMBAR_TEST_USER")
	if user == "" {
		t.Skip("subprocess only")
	}
	db, err := pgxpool.New(t.Context(), os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := New(db, "http://localhost", "rk_test_fixture", "whsec_fixture", "price_fixture")
	if err != nil {
		t.Fatal(err)
	}
	url := os.Getenv("AMBAR_TEST_SERVER")
	s.client = stripe.NewClient("rk_test_fixture", stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: &url})))
	_, _ = s.Checkout(t.Context(), user, "example@example.com")
	t.Fatal("expected interruption")
}
