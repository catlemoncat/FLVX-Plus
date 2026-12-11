export interface CostInput {
  monthly: string;
  quotaGB: string;
  usedGB: string;
  daysLeft: string;
  extraGB: string;
  extraCost: string;
}
export const blankCost = (): CostInput => ({
  monthly: "",
  quotaGB: "",
  usedGB: "",
  daysLeft: "",
  extraGB: "",
  extraCost: "",
});
export function readNumber(v: string, positive = false): number | null {
  if (!v.trim()) return null;
  const n = Number(v);

  return Number.isFinite(n) && n >= 0 && n <= 1e12 && (!positive || n > 0)
    ? n
    : null;
}
export function costEstimate(c: CostInput, cycleDays: number) {
  const monthly = readNumber(c.monthly),
    quota = readNumber(c.quotaGB, true),
    used = readNumber(c.usedGB),
    days = readNumber(c.daysLeft),
    pack = readNumber(c.extraGB, true),
    price = readNumber(c.extraCost);
  const validCycle =
    Number.isInteger(cycleDays) && cycleDays > 0 && cycleDays <= 366;
  const remaining =
    quota === null || used === null ? null : Math.max(0, quota - used);
  const elapsed =
    validCycle && days !== null && days <= cycleDays ? cycleDays - days : 0;
  const forecast =
    used === null || elapsed <= 0 ? null : (used / elapsed) * cycleDays;
  const shortage =
    quota === null || forecast === null ? null : Math.max(0, forecast - quota);
  const packs =
    shortage === null
      ? null
      : shortage === 0
        ? 0
        : pack === null
          ? null
          : Math.ceil(shortage / pack);
  const extra =
    packs === null
      ? null
      : packs === 0
        ? 0
        : price === null
          ? null
          : packs * price;

  return {
    monthly,
    remaining,
    forecast,
    shortage,
    packs,
    extra,
    total: monthly === null || extra === null ? null : monthly + extra,
  };
}
