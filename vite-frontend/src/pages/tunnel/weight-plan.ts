import type { TopologyDraft, TopologyMember } from "./topology";
export type WeightPolicy = "quota" | "reset" | "balanced";
export type WeightPlanRow = {
  nodeId: number;
  name: string;
  capacityMbps: number;
  remainingGB: number;
  daysLeft: number;
  headroomMbps: number;
  cpu: number;
  memory: number;
  quotaAt: number;
  metricAt: number;
  extraCostPerGB?: number;
  weight: number;
  share: number;
  problem?: string;
};
export type WeightPlanResult = {
  policy: WeightPolicy;
  at: number;
  expiresAt: number;
  ready: boolean;
  rows: WeightPlanRow[];
};
export type WeightGroup = { role: "chain" | "exit"; index: number };
export function weightGroupMembers<D extends TopologyDraft>(
  draft: D,
  group: WeightGroup,
): TopologyMember[] {
  if (draft.type !== 2) return [];

  return group.role === "exit"
    ? group.index === 0
      ? (draft.outNodeId ?? [])
      : []
    : (draft.chainNodes?.[group.index] ?? []);
}
/** Include every current member field and topology, not only IDs. */
export function weightDraftSignature(draft: TopologyDraft): string {
  return JSON.stringify(draft);
}
export function canPlanWeights(members: TopologyMember[]): boolean {
  return (
    members.length >= 2 &&
    members.length <= 32 &&
    new Set(members.map((n) => n.nodeId)).size === members.length &&
    members.every(
      (n) =>
        n.nodeId > 0 &&
        /^w:[1-9]\d{0,3}$/.test(n.strategy ?? "") &&
        Number(n.strategy!.slice(2)) <= 1000,
    )
  );
}
export function applyWeightPlan<D extends TopologyDraft>(
  draft: D,
  group: WeightGroup,
  signature: string,
  result: WeightPlanResult,
  now: number,
): D {
  if (
    weightDraftSignature(draft) !== signature ||
    !result.ready ||
    !Number.isFinite(result.at) ||
    !Number.isFinite(result.expiresAt) ||
    now < result.at - 300000 ||
    now >= result.expiresAt ||
    result.expiresAt - result.at !== 60000
  )
    return draft;
  const members = weightGroupMembers(draft, group);

  if (
    !canPlanWeights(members) ||
    result.rows.length !== members.length ||
    !result.rows.every(
      (r, i) =>
        r.nodeId === members[i].nodeId &&
        !r.problem &&
        Number.isInteger(r.weight) &&
        r.weight >= 1 &&
        r.weight <= 1000,
    )
  )
    return draft;
  const weights = new Map(result.rows.map((r) => [r.nodeId, r.weight]));
  const update = <T extends TopologyMember>(list: T[]): T[] =>
    list.map((n) => ({ ...n, strategy: "w:" + weights.get(n.nodeId) }));

  return group.role === "exit"
    ? { ...draft, outNodeId: update(draft.outNodeId ?? []) }
    : {
        ...draft,
        chainNodes: (draft.chainNodes ?? []).map((g, i) =>
          i === group.index ? update(g) : g,
        ),
      };
}
