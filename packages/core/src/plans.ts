/** Plans: one source for the landing pricing and the app settings. Rename plans or change limits here only. */

export type PlanId = "seed" | "plus";

export type Plan = {
  id: PlanId;
  name: string;
  /** Price in euros. */
  monthly: number;
  storage: string;
  readings: string;
};

export const plans: Plan[] = [
  {
    id: "seed",
    name: "Seed",
    monthly: 0,
    storage: "2 GB of storage",
    readings: "300 readings a month",
  },
  {
    id: "plus",
    name: "Plus",
    monthly: 7.99,
    storage: "75 GB of storage",
    readings: "3,000 readings a month",
  },
];
