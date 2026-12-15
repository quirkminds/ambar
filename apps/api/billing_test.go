package main

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"ambar/api/auth"
	"ambar/api/billing"
	"github.com/stripe/stripe-go/v87/webhook"
)

func TestBillingRoutes(t *testing.T) {
	pool := testPool(t)
	const secret = "whsec_local_fixture"
	service, err := billing.New(pool, app, "rk_test_fixture", secret, "price_fixture")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	mailer := &captureMailer{}
	h := withContract(newRouter(&api{logger: slog.New(slog.NewJSONHandler(&logs, nil)), db: pool, auth: auth.NewService(pool, mailer, []byte("test-secret-test-secret-test-secret"), app), billing: service, allowedOrigins: []string{app}}))
	headers := map[string]string{"Content-Type": "application/json", "Origin": app}
	email := "billing-" + randomSuffix() + "@example.com"
	const addr = "192.0.2.3:1"
	request(h, "POST", "/v1/auth/email", addr, headers, fmt.Sprintf(`{"email":%q}`, email))
	login := request(h, "POST", "/v1/auth/email/verify", addr, headers, fmt.Sprintf(`{"email":%q,"code":%q}`, email, mailer.code))
	if login.Code != 200 {
		t.Fatal(login.Code)
	}
	defer pool.Exec(t.Context(), "DELETE FROM users WHERE email=$1", email)
	headers["Cookie"] = login.Result().Cookies()[0].String()
	rec := request(h, "GET", "/v1/billing", addr, headers, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"plan":"seed"`) {
		t.Fatal(rec.Body)
	}
	rec = request(h, "POST", "/v1/billing/refresh", addr, headers, "{}")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"plan":"seed"`) {
		t.Fatal(rec.Body)
	}
	_, err = pool.Exec(t.Context(), `INSERT INTO billing_accounts(user_id,customer_id,subscription_id,subscription_status,price_id,current_period_start,current_period_end,last_synced_at,access_until,last_paid_invoice_id)
 SELECT id,'cus_'||id,'sub_local','active','price_private',now()-interval '1 day',now()+interval '1 day',now(),now()+interval '1 day','in_private' FROM users WHERE email=$1`, email)
	if err != nil {
		t.Fatal(err)
	}
	rec = request(h, "GET", "/v1/billing", addr, headers, "")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), `"plan":"plus"`) || !strings.Contains(rec.Body.String(), `"accessUntil"`) || strings.Contains(rec.Body.String(), "private") {
		t.Fatal(rec.Body)
	}
	for _, path := range []string{"checkout", "portal", "refresh"} {
		rec = request(h, "POST", "/v1/billing/"+path, addr, headers, `{"customer":"cus_other"}`)
		if rec.Code != 400 {
			t.Fatal(rec.Code)
		}
	}
	payload := []byte(`{"id":"evt_unknown","type":"invoice.paid","data":{"object":{"customer":"cus_unknown"}}}`)
	for _, tc := range []struct {
		secret    string
		timestamp time.Time
		status    int
	}{
		{secret, time.Now(), http.StatusNoContent},
		{secret, time.Now().Add(-time.Hour), http.StatusBadRequest},
		{"whsec_wrong", time.Now(), http.StatusBadRequest},
	} {
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: payload, Secret: tc.secret, Timestamp: tc.timestamp})
		rec = request(h, "POST", "/v1/billing/webhook", addr, map[string]string{"Stripe-Signature": signed.Header}, string(payload))
		if rec.Code != tc.status {
			t.Fatalf("webhook: %d %s", rec.Code, rec.Body)
		}
	}

	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"id":"evt_unknown","type":"invoice.paid","livemode":true}`, 400},
		{`{"id":"evt_unknown","type":"invoice.paid"`, 400},
		{`{"type":"customer.created"}`, 204},
		{strings.Repeat("x", 1<<20+1), 400},
	} {
		signed := webhook.GenerateTestSignedPayload(&webhook.UnsignedPayload{Payload: []byte(tc.body), Secret: secret})
		rec = request(h, "POST", "/v1/billing/webhook", addr, map[string]string{"Stripe-Signature": signed.Header}, tc.body)
		if rec.Code != tc.status {
			t.Fatalf("webhook status %d, want %d", rec.Code, tc.status)
		}
	}
}
