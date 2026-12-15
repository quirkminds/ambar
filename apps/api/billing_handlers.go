package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"

	"ambar/api/billing"
)

func billingUnavailable(w http.ResponseWriter, r *http.Request) {
	writeProblem(w, r, 503, "network", "Billing is unavailable. Try again later.")
}

func (a *api) handleBilling(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	state, err := a.billing.State(ctx, sessionFrom(ctx).UserID)
	if err != nil {
		billingUnavailable(w, r)
		return
	}
	writeJSON(w, 200, state)
}

func (a *api) handleCheckout(w http.ResponseWriter, r *http.Request) { a.billingRedirect(w, r, true) }
func (a *api) handlePortal(w http.ResponseWriter, r *http.Request)   { a.billingRedirect(w, r, false) }

func (a *api) billingRedirect(w http.ResponseWriter, r *http.Request, checkout bool) {
	if !decodeJSON(w, r, &struct{}{}) {
		return
	}
	if a.billing == nil {
		billingUnavailable(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	session := sessionFrom(ctx)
	var url string
	var err error
	if checkout {
		url, err = a.billing.Checkout(ctx, session.UserID, session.Email)
	} else {
		url, err = a.billing.Portal(ctx, session.UserID)
	}
	if err != nil || url == "" {
		billingUnavailable(w, r)
		return
	}
	writeJSON(w, 200, map[string]string{"url": url})
}

func (a *api) handleStripeEvent(w http.ResponseWriter, r *http.Request) {
	if a.billing == nil {
		billingUnavailable(w, r)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
	defer cancel()
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		err = billing.ErrInvalid
	} else {
		err = a.billing.Event(ctx, body, r.Header.Get("Stripe-Signature"))
	}
	if errors.Is(err, billing.ErrInvalid) {
		writeProblem(w, r, 400, "bad-request", "Invalid Stripe notification.")
		return
	}
	if err != nil {
		billingUnavailable(w, r)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *api) handleRefreshBilling(w http.ResponseWriter, r *http.Request) {
	if !decodeJSON(w, r, &struct{}{}) {
		return
	}
	if a.billing != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 12*time.Second)
		defer cancel()
		if err := a.billing.Refresh(ctx, sessionFrom(ctx).UserID); err != nil {
			billingUnavailable(w, r)
			return
		}
	}
	a.handleBilling(w, r)
}
