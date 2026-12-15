/** Plans: one source for the landing pricing and the app settings. Rename plans or change limits here only. */

export type PlanId = "seed" | "plus";

const GB = 1024 ** 3;

export type Plan = {
  id: PlanId;
  name: string;
  /** Price in euros. The free plan has no yearly price. */
  monthly: number;
  yearly?: number;
  /** What the API enforces per vault (apps/api checks that it matches). */
  storageBytes: number;
  storage: string;
  readings: string;
  moments: string;
};

function storageCopy(bytes: number) {
  return `${bytes / GB} GB of storage`;
}

export const plans: Plan[] = [
  {
    id: "seed",
    name: "Seed",
    monthly: 0,
    storageBytes: 2 * GB,
    storage: storageCopy(2 * GB),
    readings: "300 readings a month",
    moments: "Up to 2,000 moments",
  },
  {
    id: "plus",
    name: "Plus",
    monthly: 7.99,
    storageBytes: 75 * GB,
    storage: storageCopy(75 * GB),
    readings: "3,000 readings a month",
    moments: "Unlimited moments",
  },
];
