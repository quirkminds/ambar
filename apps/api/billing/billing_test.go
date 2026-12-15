package billing

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"ambar/api/migrations"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"
	stripe "github.com/stripe/stripe-go/v87"
	"github.com/stripe/stripe-go/v87/webhook"
)

func fixtureSubscription(price, status, invoice string, start, end int64) string {
	return fmt.Sprintf(`{"id":"sub_1","status":%q,"items":{"data":[
 {"id":"si_other","price":{"id":"price_other"}},
 {"id":"si_plus","price":{"id":%q},"current_period_start":%d,"current_period_end":%d}
 ]},"latest_invoice":{"id":"in_plus","status":%q,"lines":{"data":[{
 "parent":{"subscription_item_details":{"subscription_item":"si_plus","proration":false}},
 "pricing":{"price_details":{"price":%q}},"period":{"start":%d,"end":%d}
 }]}}}`, status, price, start, end, invoice, price, start, end)
}

func paidFixture(price string) string {
	now := time.Now().Unix()
	return fixtureSubscription(price, "active", "paid", now-3600, now+3600)
}

func TestConfiguration(t *testing.T) {
	if s, err := New(nil, "", "", "", ""); err != nil || s != nil {
		t.Fatal("expected billing disabled")
	}
	for _, key := range []string{"", "sk_live_example", "pk_test_example"} {
		if _, err := New(nil, "http://localhost", key, "whsec_example", "price_plus"); err == nil {
			t.Fatal("invalid configuration accepted")
		}
	}
}

func TestSubscriptionLifecycle(t *testing.T) {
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
	if err := migrations.Up(ctx, db); err != nil {
		t.Fatal(err)
	}
	var user string
	if err := db.QueryRow(ctx, "INSERT INTO users(email) VALUES(gen_random_uuid()::text || '@example.com') RETURNING id").Scan(&user); err != nil {
		t.Fatal(err)
	}
	defer db.Exec(ctx, "DELETE FROM users WHERE id=$1", user)
	const customer = "cus_billing_fixture"
	var subscriptions atomic.Value
	subscriptions.Store("[]")
	var created atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /v1/customers":
			fmt.Fprintf(w, `{"id":%q}`, customer)
		case "GET /v1/subscriptions":
			if r.URL.Query().Get("customer") != customer || r.URL.Query().Get("price") != "price_plus" || r.URL.Query().Get("status") != "all" {
				t.Error("wrong filter")
			}
			fmt.Fprintf(w, `{"object":"list","data":%s,"has_more":false}`, subscriptions.Load())
		case "POST /v1/checkout/sessions":
			if r.FormValue("mode") != "subscription" || r.FormValue("line_items[0][price]") != "price_plus" || r.Header.Get("Idempotency-Key") == "" {
				t.Error("unexpected checkout parameters")
			}
			created.Add(1)
			fmt.Fprint(w, `{"id":"cs_1","url":"https://checkout.stripe.com/example"}`)
		case "GET /v1/checkout/sessions/cs_1":
			fmt.Fprint(w, `{"id":"cs_1","status":"open","url":"https://checkout.stripe.com/example"}`)
		case "POST /v1/billing_portal/sessions":
			if r.FormValue("customer") != customer {
				t.Error("wrong customer")
			}
			fmt.Fprint(w, `{"url":"https://billing.stripe.com/example"}`)
		default:
			t.Errorf("unexpected Stripe path %s", r.URL.Path)
			w.WriteHeader(400)
		}
	}))
	defer server.Close()
	s, err := New(db, "http://localhost", "rk_test_example", "whsec_example", "price_plus")
	if err != nil {
		t.Fatal(err)
	}
	s.client = stripe.NewClient("rk_test_example", stripe.WithBackends(stripe.NewBackendsWithConfig(&stripe.BackendConfig{URL: &server.URL})))
	checkout := func(want string) {
		t.Helper()
		url, err := s.Checkout(ctx, user, "billing@example.com")
		if err != nil || url != "https://"+want+".stripe.com/example" {
			t.Fatalf("redirect %s: %v", url, err)
		}
	}
	checkout("checkout")
	checkout("checkout")
	if created.Load() != 1 {
		t.Fatal("duplicate checkout")
	}
	start := time.Now().Unix() - 3600
	end := start + 7200
	paid := fixtureSubscription("price_plus", "active", "paid", start, end)
	renewed := strings.Replace(fixtureSubscription("price_plus", "active", "paid", start+1800, end+7200), "in_plus", "in_renewed", 1)
	pastDue := fixtureSubscription("price_plus", "past_due", "open", end, end+7200)
	canceled := fixtureSubscription("price_plus", "canceled", "paid", start, end)
	for i, tc := range []struct {
		data, status, plan string
		subscribed, cancel bool
	}{
		{fixtureSubscription("price_plus", "active", "open", start, end), "active", "seed", true, false},
		{paid, "active", "plus", true, false},
		{strings.Replace(paid, `"id":"sub_1"`, `"id":"sub_1","cancel_at_period_end":true`, 1), "active", "plus", true, true},
		{pastDue, "past_due", "plus", true, false},
		{pastDue, "past_due", "seed", true, false},
		{renewed, "active", "plus", true, false},
		{fixtureSubscription("price_plus", "incomplete_expired", "open", start, end), "incomplete_expired", "seed", false, false},
		{fixtureSubscription("price_plus", "incomplete", "open", start, end), "incomplete", "seed", true, false},
		{strings.Replace(canceled, "sub_1", "sub_old", 1) + "," + paid, "active", "plus", true, false},
		{canceled, "canceled", "seed", false, false},
		{"", "", "seed", false, false},
	} {
		subscriptions.Store("[" + tc.data + "]")
		event := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Secret: s.secret, Payload: fmt.Appendf(nil, `{"id":"evt_%s_%d","type":"invoice.paid","data":{"object":{"customer":"cus_billing_fixture"}}}`, user, i)})
		if err := s.Event(ctx, event.Payload, event.Header); err != nil {
			t.Fatal(err)
		}
		state, err := s.State(ctx, user)
		if err != nil || state.Plan != tc.plan || !state.Enabled || state.Subscribed != tc.subscribed || state.CancelAtPeriodEnd != tc.cancel || state.SubscriptionStatus != tc.status || state.LastSyncedAt == nil {
			t.Fatalf("state %+v: %v", state, err)
		}
		wantEnd := end
		if tc.data == renewed {
			wantEnd = end + 7200
			var invoice string
			if err := db.QueryRow(ctx, "SELECT last_paid_invoice_id FROM billing_accounts WHERE user_id=$1", user).Scan(&invoice); err != nil || invoice != "in_renewed" {
				t.Fatalf("renewal invoice %s: %v", invoice, err)
			}
		}
		if tc.plan == "plus" && (state.AccessUntil == nil || state.AccessUntil.Unix() != wantEnd) {
			t.Fatalf("incorrect paid period: %+v", state)
		}
		if tc.status == "past_due" && tc.plan == "plus" {
			var invoice, price string
			if err := db.QueryRow(ctx, "SELECT last_paid_invoice_id,price_id FROM billing_accounts WHERE user_id=$1", user).Scan(&invoice, &price); err != nil || invoice != "in_plus" || price != "price_plus" || state.CurrentPeriodStart.Unix() != end || state.CurrentPeriodEnd.Unix() != end+7200 {
				t.Fatalf("renewal lost payment history: %+v %v", state, err)
			}
			if _, err := db.Exec(ctx, "UPDATE billing_accounts SET access_until=now() WHERE user_id=$1", user); err != nil {
				t.Fatal(err)
			}
			expired, err := s.State(ctx, user)
			if err != nil || expired.Plan != "seed" {
				t.Fatal("expired access survived without webhook")
			}
		}
		if tc.subscribed {
			checkout("billing")
		}
	}
}

func TestPeriodProof(t *testing.T) {
	s := Service{price: "price_plus"}
	original := fixtureSubscription(s.price, "active", "paid", 100, 200)
	for _, tc := range []struct {
		name, from, to string
		grants         bool
	}{
		{"paid", "in_plus", "in_plus", true},
		{"proration", `"proration":false`, `"proration":true`, false},
		{"other item", `"subscription_item":"si_plus"`, `"subscription_item":"si_other"`, false},
		{"other price", `"price":"price_plus"`, `"price":"different"`, false},
		{"previous month", `"start":100`, `"start":10`, false},
		{"unpaid", `"paid"`, `"open"`, false},
		{"revoked", `"active"`, `"canceled"`, false},
		{"longer invoice", `"end":200`, `"end":300`, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var sub stripe.Subscription
			if err := json.Unmarshal([]byte(strings.Replace(original, tc.from, tc.to, 1)), &sub); err != nil {
				t.Fatal(err)
			}
			state, err := s.snapshot(t.Context(), &sub)
			if err != nil || (state.access != nil) != tc.grants || (tc.grants && state.access.Unix() != 200) {
				t.Fatalf("access=%v err=%v", state.access, err)
			}
		})
	}
}
