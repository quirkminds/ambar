package billing

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"ambar/api/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

// Exercise the real SDK, connection pool and row locks without calling Stripe.
func TestBillingStress(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Postgres")
	}
	_ = godotenv.Load("../.env.local")
	ctx := t.Context()
	db, err := pgxpool.New(ctx, os.Getenv("DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err = migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	var users []string
	defer func() {
		if _, err := db.Exec(ctx, "DELETE FROM users WHERE id::text=ANY($1)", users); err != nil {
			t.Error(err)
		}
	}()
	for range 16 {
		var id string
		if err := db.QueryRow(ctx, "INSERT INTO users(email) VALUES(gen_random_uuid()::text || '@example.com') RETURNING id").Scan(&id); err != nil {
			t.Fatal(err)
		}
		users = append(users, id)
	}
	var customers, checkouts atomic.Int32
	var phase atomic.Value
	phase.Store("new")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.URL.Path == "/v1/customers":
			customers.Add(1)
			fmt.Fprintf(w, `{"id":"cus_%s"}`, strings.TrimPrefix(r.Header.Get("Idempotency-Key"), "customer-"))
		case r.URL.Path == "/v1/subscriptions":
			mode := phase.Load().(string)
			switch mode {
			case "timeout":
				<-r.Context().Done()
				return
			case "500", "429":
				if mode == "500" {
					w.WriteHeader(500)
				} else {
					w.WriteHeader(429)
				}
				fmt.Fprint(w, `{"error":{"type":"api_error","message":"fixture"}}`)
				return
			case "broken":
				fmt.Fprint(w, `{"data":`)
				return
			case "paid":
				fmt.Fprintf(w, `{"object":"list","data":[%s]}`, paidFixture("price_fixture"))
				return
			}
			fmt.Fprint(w, `{"object":"list","data":[]}`)
		case r.URL.Path == "/v1/checkout/sessions":
			checkouts.Add(1)
			c := r.FormValue("customer")
			fmt.Fprintf(w, `{"id":"cs_%s","url":"https://checkout.stripe.com/%s"}`, c, c)
		case strings.HasPrefix(r.URL.Path, "/v1/checkout/sessions/cs_"):
			c := strings.TrimPrefix(r.URL.Path, "/v1/checkout/sessions/cs_")
			if phase.Load() == "completing" {
				phase.Store("paid")
				fmt.Fprint(w, `{"id":"cs_old","status":"complete"}`)
				return
			}
			fmt.Fprintf(w, `{"status":"open","url":"https://checkout.stripe.com/%s"}`, c)
		case r.URL.Path == "/v1/billing_portal/sessions":
			fmt.Fprintf(w, `{"url":"https://billing.stripe.com/%s"}`, r.FormValue("customer"))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	s, err := New(db, "http://localhost", "rk_test_fixture", "whsec_fixture", "price_fixture")
	if err != nil {
		t.Fatal(err)
	}
	s.client = stripe.NewClient("rk_test_fixture", stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: &server.URL, MaxNetworkRetries: stripe.Int64(0), LeveledLogger: &stripe.LeveledLogger{Level: stripe.LevelNull}})))
	events := make(map[string]*webhook.SignedPayload)
	sign := func() {
		for _, user := range users {
			events[user] = webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Secret: s.secret, Payload: fmt.Appendf(nil, `{"id":"evt_%s_%s","type":"invoice.paid","data":{"object":{"customer":"cus_%s"}}}`, user, phase.Load(), user)})
		}
	}
	burst := func(n int, mode string) {
		t.Helper()
		phase.Store(mode)
		sign()
		var wg sync.WaitGroup
		start := make(chan struct{})
		for i := range n {
			wg.Go(func() {
				<-start
				call, cancel := context.WithTimeout(ctx, 12*time.Second)
				defer cancel()
				user := users[i%len(users)]
				if mode != "new" && i%3 != 0 {
					e := events[user]
					if err := s.Event(call, e.Payload, e.Header); err != nil {
						t.Error(err)
					}
					return
				}
				url, err := s.Checkout(call, user, user+"@example.com")
				host := "checkout"
				if mode == "paid" {
					host = "billing"
				}
				if err != nil || url != "https://"+host+".stripe.com/cus_"+user {
					t.Errorf("wrong redirect for %s: %v", mode, err)
				}
			})
		}
		now := time.Now()
		close(start)
		wg.Wait()
		t.Logf("%s: %d simultaneous operations in %s", mode, n, time.Since(now))
		for _, user := range users {
			state, err := s.State(ctx, user)
			if err != nil || (state.Plan == "plus") != (mode == "paid") || state.Subscribed != (mode == "paid") {
				t.Fatalf("%s: %+v %v", mode, state, err)
			}
		}
	}
	burst(256, "new")
	burst(512, "paid")
	phase.Store("failed")
	sign()
	e := events[users[0]]
	for _, mode := range []string{"500", "429", "broken", "timeout"} {
		phase.Store(mode)
		call, cancel := context.WithTimeout(ctx, 150*time.Millisecond)
		err := s.Event(call, e.Payload, e.Header)
		cancel()
		if err == nil {
			t.Errorf("accepted %s", mode)
		}
		state, err := s.State(ctx, users[0])
		if err != nil || state.Plan != "plus" {
			t.Fatalf("lost subscription after %s", mode)
		}
	}
	burst(512, "canceled")
	if customers.Load() != 16 || checkouts.Load() != 16 {
		t.Fatalf("%d customers, %d checkouts", customers.Load(), checkouts.Load())
	}
	phase.Store("completing")
	url, err := s.Checkout(ctx, users[0], "test@example.com")
	if err != nil || !strings.HasPrefix(url, "https://billing.stripe.com/") || checkouts.Load() != 16 {
		t.Errorf("checkout completed during retry: %d sessions, %v", checkouts.Load(), err)
	}
}
