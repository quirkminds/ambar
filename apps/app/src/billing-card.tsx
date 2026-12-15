import { plans } from "@ambar/core";
import { Button } from "@ambar/ui/components/button";
import { SkeletonLines, SkeletonSwap } from "@ambar/ui/components/skeleton-swap";
import { useCallback, useEffect, useRef, useState } from "react";
import { useSearchParams } from "react-router";
import * as v from "valibot";

import { apiUrl } from "./api-url.ts";

const billingSchema = v.object({
  plan: v.picklist(["seed", "plus"]),
  enabled: v.boolean(),
  subscribed: v.boolean(),
  cancelAtPeriodEnd: v.boolean(),
  subscriptionStatus: v.optional(v.string()),
  accessUntil: v.optional(v.string()),
});

type Billing = v.InferOutput<typeof billingSchema>;

const mock: Billing = { plan: "seed", enabled: false, subscribed: false, cancelAtPeriodEnd: false };

const plus = plans.find((plan) => plan.id === "plus");

function planMessage(state: Billing, result: string | null) {
  const end = state.accessUntil && new Date(state.accessUntil).toLocaleDateString("en-GB", { dateStyle: "long" });
  const overdue = state.subscriptionStatus === "past_due" || state.subscriptionStatus === "unpaid";

  if (state.plan === "plus") {
    if (state.cancelAtPeriodEnd && end) return `Plus ends on ${end}.`;

    if (overdue && end) return `Your renewal failed. You have Plus until ${end}. Check your payment method in Stripe.`;

    return end ? `Your paid period ends on ${end}.` : "Plus is active.";
  }

  if (overdue) return "Your renewal failed. Check your payment method in Stripe.";

  if (state.subscriptionStatus === "paused") return "Your subscription is paused.";

  if (result === "success" || state.subscribed) return "Waiting for payment confirmation from Stripe.";

  if (result === "cancel") return "Checkout canceled.";

  return "";
}

async function readPlan(signal: AbortSignal, refresh: boolean): Promise<Billing> {
  if (!apiUrl) return mock;

  const options: RequestInit = { credentials: "include", signal };

  if (refresh) {
    options.method = "POST";
    options.headers = { "Content-Type": "application/json" };
    options.body = "{}";
  }

  const response = await fetch(`${apiUrl}/v1/billing${refresh ? "/refresh" : ""}`, options);

  if (!response.ok) throw new Error("Plan unavailable");

  return v.parse(billingSchema, await response.json());
}

export function BillingCard() {
  const [params, setParams] = useSearchParams();
  const [result] = useState(() => params.get("billing"));
  const [billing, setBilling] = useState<Billing>();
  const [failed, setFailed] = useState(false);
  const [busy, setBusy] = useState(false);
  const [redirectFailed, setRedirectFailed] = useState(false);
  const loadAbort = useRef<AbortController | null>(null);
  const loadTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const redirectAbort = useRef<AbortController | null>(null);

  useEffect(() => {
    if (params.has("billing")) {
      const next = new URLSearchParams(params);

      next.delete("billing");
      setParams(next, { replace: true });
    }
  }, [params, setParams]);

  const loadPlan = useCallback((force = false) => {
    loadAbort.current?.abort();
    clearTimeout(loadTimer.current);

    const controller = new AbortController();

    loadAbort.current = controller;
    let attempts = 0;

    async function refresh() {
      try {
        const recheck = (force && attempts === 0) || (result === "success" && attempts % 3 === 0);
        const state = await readPlan(controller.signal, recheck);

        if (controller.signal.aborted) return;
        setBilling(state);
        setFailed(false);

        // Checkout can return before the signed invoice event arrives.
        if (result === "success" && state.enabled && state.plan === "seed" && attempts++ < 12) {
          loadTimer.current = setTimeout(refresh, 4000);
        }
      } catch {
        if (!controller.signal.aborted) setFailed(true);
      }
    }

    void refresh();
  }, [result]);

  useEffect(() => {
    loadPlan();

    return () => {
      loadAbort.current?.abort();
      clearTimeout(loadTimer.current);
      redirectAbort.current?.abort();
    };
  }, [loadPlan]);

  async function redirect() {
    redirectAbort.current?.abort();
    const controller = new AbortController();

    redirectAbort.current = controller;
    setBusy(true);
    setRedirectFailed(false);

    try {
      const action = billing?.subscribed ? "portal" : "checkout";

      const response = await fetch(`${apiUrl}/v1/billing/${action}`, {
        method: "POST",
        credentials: "include",
        headers: { "Content-Type": "application/json" },
        body: "{}",
        signal: controller.signal,
      });

      if (!response.ok) throw new Error("Billing unavailable");

      const { url } = v.parse(v.object({ url: v.string() }), await response.json());

      if (controller.signal.aborted) return;
      const target = new URL(url);

      if (!["https://checkout.stripe.com", "https://billing.stripe.com"].includes(target.origin)) {
        throw new Error("Unexpected billing destination");
      }

      window.location.assign(target.href);
    } catch {
      if (controller.signal.aborted) return;
      setBusy(false);
      setRedirectFailed(true);
    }
  }

  const current = plans.find((plan) => plan.id === billing?.plan);
  const pending = result === "success" && billing?.enabled && billing.plan === "seed";

  return (
    <section className="flex flex-col gap-3 rounded-2xl border bg-card p-6">
      <h2 className="text-lg">Plan</h2>
      <SkeletonSwap ready={Boolean(billing) || failed} label="Plan" skeleton={<SkeletonLines />} className="min-h-24">
        <div className="flex flex-col items-start gap-3 text-sm text-muted-foreground">
          {billing && current && !failed && (
            <>
              <p>
                <strong className="text-foreground">{current.name}</strong> · {current.storage} · {current.readings}
              </p>
              <output className="empty:hidden">{planMessage(billing, result)}</output>
              {billing.enabled && plus && (billing.subscribed || !pending) && (
                <Button tone="ink" loading={busy} onClick={redirect}>
                  {billing.subscribed ? "Manage subscription" : `Upgrade to Plus · €${plus.monthly}/month`}
                </Button>
              )}
              {redirectFailed && <p role="alert">We couldn't open Stripe. Try again.</p>}
            </>
          )}
          {failed && <p role="alert">We couldn't load your plan.</p>}
          {(failed || pending) && (
            <Button tone="cloud" onClick={() => loadPlan(true)}>
              {failed ? "Try again" : "Check payment status"}
            </Button>
          )}
        </div>
      </SkeletonSwap>
    </section>
  );
}
