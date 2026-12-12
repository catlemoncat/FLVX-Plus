// Planning only: these values are not measurements and never modify a tunnel.
export interface CapacityMember {
  nodeId: number;
  strategy?: string;
}
export interface CapacityTunnel {
  id: number;
  name: string;
  type: number;
  inNodeId: CapacityMember[];
  chainNodes?: CapacityMember[][];
  outNodeId?: CapacityMember[];
}
export interface CapacityStage {
  label: string;
  members: CapacityMember[];
}
export type BandwidthInputs = Record<number, string>;
export function buildStages(tunnel: CapacityTunnel): CapacityStage[] {
  const groups: CapacityStage[] = [
    { label: "入口", members: tunnel.inNodeId },
    ...(tunnel.type === 2
      ? (tunnel.chainNodes ?? []).map((members, i) => ({
          label: `中转 ${i + 1}`,
          members,
        }))
      : []),
    ...(tunnel.type === 2
      ? [{ label: "出口", members: tunnel.outNodeId ?? [] }]
      : []),
  ];

  return groups.map(({ label, members }) => ({
    label,
    members: [...new Map(members.map((m) => [m.nodeId, m])).values()],
  }));
}
export function readCapacity(value: string | undefined): number | null {
  if (!value?.trim()) return null;
  const n = Number(value);

  return Number.isFinite(n) && n >= 0 && n <= 1_000_000 ? n : null;
}
export function estimateCapacity(
  stages: CapacityStage[],
  inputs: BandwidthInputs,
  destination: string,
) {
  const seen = new Set<number>();
  let sharedNode = false;
  const capacities = stages.map((stage) => {
    const values = stage.members.map((m) => {
      if (seen.has(m.nodeId)) sharedNode = true;
      seen.add(m.nodeId);

      return readCapacity(inputs[m.nodeId]);
    });
    const known = values.length > 0 && values.every((v) => v !== null);

    return {
      label: stage.label,
      capacity: known
        ? values.reduce<number>((sum, v) => sum + (v ?? 0), 0)
        : null,
      singlePathCapacity: known ? Math.max(...values.map((v) => v ?? 0)) : null,
    };
  });
  const final = readCapacity(destination);

  capacities.push({
    label: "最终目标",
    capacity: final,
    singlePathCapacity: final,
  });
  const complete = capacities.every((c) => c.capacity !== null);
  const limit = complete
    ? Math.min(...capacities.map((c) => c.capacity!))
    : null;
  const singlePathLimit = complete
    ? Math.min(...capacities.map((c) => c.singlePathCapacity!))
    : null;

  return {
    capacities,
    limit,
    singlePathLimit,
    sharedNode,
    bottlenecks:
      limit === null
        ? []
        : capacities.filter((c) => c.capacity === limit).map((c) => c.label),
  };
}
