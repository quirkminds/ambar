import { Annotation } from "@ambar/ui/components/annotation";
import { buttonVariants } from "@ambar/ui/components/button";
import { FirstMomentDialog } from "@ambar/ui/components/first-moment-dialog";
import { withThemeParam } from "@ambar/ui/lib/theme";
import { CheckIcon } from "@phosphor-icons/react";
import { useEffect, useRef, type ReactNode } from "react";

import type { Plan } from "@ambar/core";
import { attachAmberInteraction } from "@/lib/amber-interaction.ts";


const euros = new Intl.NumberFormat("en-IE", { style: "currency", currency: "EUR", minimumFractionDigits: 0, maximumFractionDigits: 2 });

type PricingPlansProps = {
  plans: Plan[];
  appUrl: string;
  /** Photo that develops behind the onboarding title. */
  onboardingBackdrop?: string;
  apiUrl?: string;
  /** Server-rendered specimens, enhanced once this island becomes visible. */
  seed?: ReactNode;
  leaf?: ReactNode;
};

export function PricingPlans({ plans, appUrl, onboardingBackdrop, apiUrl, seed, leaf }: PricingPlansProps) {
  const root = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (root.current) return attachAmberInteraction(root.current);
  }, []);

  return (
    <div ref={root} className="flex flex-col items-start gap-8">
      <ul className="grid w-full gap-6 sm:grid-cols-2">
        {plans.map((plan) => (
          <li
            key={plan.id}
            className="flex flex-col overflow-hidden rounded-3xl border bg-card shadow-[0_1px_2px_rgb(20_20_20/0.05),0_8px_24px_rgb(20_20_20/0.06)] dark:shadow-[0_8px_24px_rgb(0_0_0/0.35)]"
          >
            <div className="px-6 pt-10 pb-8">{plan.id === "seed" ? seed : leaf}</div>
            <div className="flex flex-1 flex-col gap-5 border-t p-6">
              <h3 className="text-2xl">{plan.name}</h3>
              <p className="flex items-baseline gap-2">
                <span className="font-heading text-4xl font-bold">{euros.format(plan.monthly)}</span>
                <span className="text-muted-foreground">
                  {plan.monthly === 0 ? <Annotation delayMs={500}>forever</Annotation> : "a month"}
                </span>
              </p>
              <ul className="flex flex-col gap-2.5 text-sm">
                {[plan.storage, plan.readings].map((line) => (
                  <li key={line} className="flex items-center gap-2.5">
                    <CheckIcon weight="bold" aria-hidden className="size-4 shrink-0 text-link" />
                    {line}
                  </li>
                ))}
              </ul>
              <div className="mt-auto pt-2">
                {plan.id === "seed" ? (
                  <FirstMomentDialog continueHref={appUrl} backdropSrc={onboardingBackdrop} apiUrl={apiUrl} tone="cloud" size="md" />
                ) : (
                  <a
                    href={`${appUrl}/login?upgrade=plus`}
                    onClick={(event) => {
                      event.currentTarget.href = withThemeParam(`${appUrl}/login?upgrade=plus`);
                    }}
                    className={buttonVariants({ tone: "leaf" })}
                  >
                    Get {plan.name}
                  </a>
                )}
              </div>
            </div>
          </li>
        ))}
      </ul>
    </div>
  );
}
