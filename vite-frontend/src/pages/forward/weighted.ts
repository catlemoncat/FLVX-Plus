export const WEIGHTED_PREFIX = "weighted:";
export const isWeighted = (strategy: string) =>
  strategy.startsWith(WEIGHTED_PREFIX);
export const splitTargets = (text: string) =>
  text
    .split(/[,\r\n]+/)
    .map((s) => s.trim())
    .filter(Boolean);
export function validateWeights(
  strategy: string,
  count: number,
): string | null {
  if (!isWeighted(strategy)) return null;
  if (count < 2 || strategy.length > 100)
    return "至少两个目标，且权重配置不能超过100字符";
  const weights = strategy
    .slice(WEIGHTED_PREFIX.length)
    .split(",")
    .map((s) => s.trim());

  if (weights.length !== count) return "权重数量必须与目标地址数量相同";
  if (
    weights.some((s) => !/^\d+$/.test(s) || Number(s) < 1 || Number(s) > 1000)
  )
    return "权重必须是1至1000的整数";

  return null;
}
