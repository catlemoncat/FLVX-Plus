export const isHopWeight = (s?: string) => !!s?.startsWith("w:");
export const hopWeightValue = (s?: string) =>
  isHopWeight(s) ? s!.slice(2) : "1";
export const groupStrategy = (s?: string) =>
  isHopWeight(s) ? "weighted" : s || "round";
export function validHopWeights(values: (string | undefined)[]) {
  return (
    !values.some(isHopWeight) ||
    values.every(
      (s) =>
        isHopWeight(s) &&
        s!.length <= 10 &&
        /^\d+$/.test(hopWeightValue(s)) &&
        Number(hopWeightValue(s)) >= 1 &&
        Number(hopWeightValue(s)) <= 1000,
    )
  );
}
