/** The existing tunnel form is the only source of truth. */
export interface TopologyMember {
  nodeId: number;
  protocol?: string;
  strategy?: string;
  connectIp?: string;
  dialIp?: string;
  dialPort?: number;
  listenIp?: string;
  port?: number;
}
export interface TopologyDraft<T extends TopologyMember = TopologyMember> {
  id?: number;
  type: number;
  inNodeId: T[];
  chainNodes?: T[][];
  outNodeId?: T[];
}
export interface TopologyStage<T extends TopologyMember> {
  role: "entry" | "chain" | "exit";
  index: number;
  label: string;
  members: T[];
}
export function topologyStages<T extends TopologyMember>(
  draft: TopologyDraft<T>,
): TopologyStage<T>[] {
  const entry: TopologyStage<T> = {
    role: "entry",
    index: 0,
    label: "入口",
    members: draft.inNodeId,
  };

  if (draft.type !== 2) return [entry];

  return [
    entry,
    ...(draft.chainNodes ?? []).map(
      (members, index): TopologyStage<T> => ({
        role: "chain",
        index,
        label: `中转 ${index + 1}`,
        members,
      }),
    ),
    { role: "exit", index: 0, label: "出口", members: draft.outNodeId ?? [] },
  ];
}
export function moveItem<T>(items: T[], from: number, to: number): T[] {
  if (
    ![from, to].every(
      (i) => Number.isInteger(i) && i >= 0 && i < items.length,
    ) ||
    from === to
  )
    return items;
  const next = items.slice();
  const [item] = next.splice(from, 1);

  next.splice(to, 0, item);

  return next;
}
export type TopologyMove =
  | { kind: "hop"; from: number; to: number }
  | {
      kind: "member";
      role: "chain" | "exit";
      index: number;
      from: number;
      to: number;
    }
  | TopologyEdit;
/** Preserve all node fields, including NAT, ports and strategy. */
export function applyTopologyMove<D extends TopologyDraft>(
  draft: D,
  action: TopologyMove,
): D {
  if (isTopologyEdit(action)) return applyTopologyEdit(draft, action);
  if (draft.type !== 2) return draft;
  const groups = draft.chainNodes ?? [];

  if (action.kind === "hop") {
    const next = moveItem(groups, action.from, action.to);

    return next === groups ? draft : { ...draft, chainNodes: next };
  }
  if (action.role === "exit" && action.index !== 0) return draft;
  if (
    action.role === "chain" &&
    (!Number.isInteger(action.index) ||
      action.index < 0 ||
      action.index >= groups.length)
  )
    return draft;
  const members =
    action.role === "exit" ? (draft.outNodeId ?? []) : groups[action.index];

  if (members.some((n) => n.nodeId <= 0)) return draft;
  const next = moveItem(members, action.from, action.to);

  if (next === members) return draft;

  return action.role === "exit"
    ? { ...draft, outNodeId: next }
    : {
        ...draft,
        chainNodes: groups.map((g, i) => (i === action.index ? next : g)),
      };
}
export function topologySignature(draft: TopologyDraft): string {
  return JSON.stringify([
    draft.id ?? null,
    draft.type,
    topologyStages(draft).map((s) => s.members.map((m) => m.nodeId)),
  ]);
}
export const TOPOLOGY_DRAG_TYPE = "application/x-flvx-hop";
export function parseHopDrop(
  raw: string,
  draft: TopologyDraft,
  to: number,
): TopologyMove | null {
  if (raw.length > 100000 || draft.type !== 2) return null;
  try {
    const data = JSON.parse(raw);

    if (!data || data.signature !== topologySignature(draft)) return null;
    const groups = draft.chainNodes ?? [];

    if (
      ![data.from, to].every(
        (i) => Number.isInteger(i) && i >= 0 && i < groups.length,
      ) ||
      data.from === to
    )
      return null;

    return { kind: "hop", from: data.from, to };
  } catch {
    return null;
  }
}
export function strategyText(members: TopologyMember[]): string {
  const member = members.find((m) => m.nodeId > 0);

  if (!member) return "未配置";
  const strategy = member.strategy;

  if (strategy?.startsWith("w:")) return "加权随机";
  switch (strategy) {
    case "fifo":
      return "主备 · 按顺序";
    case "round":
      return "轮询";
    case "rand":
      return "随机";
    case "best":
      return "最优出口";
    default:
      return strategy || "默认策略";
  }
}
export function topologyWarnings(draft: TopologyDraft): string[] {
  const warnings: string[] = [];
  const seen = new Set<number>();

  for (const stage of topologyStages(draft)) {
    const real = stage.members.filter((m) => m.nodeId > 0);

    if (!real.length) warnings.push(`${stage.label}尚未选择节点`);
    for (const m of real) {
      if (seen.has(m.nodeId)) warnings.push(`节点 #${m.nodeId} 重复出现`);
      seen.add(m.nodeId);
      if (
        (m.dialIp || m.dialPort || m.listenIp) &&
        (!m.dialIp || !m.dialPort || !m.listenIp || !m.port)
      )
        warnings.push(`节点 #${m.nodeId} 的 NAT 映射不完整`);
    }
  }

  return [...new Set(warnings)];
}

/* ---- Structural edits (add / remove / transfer nodes, add / remove relay stages). ----
 * New members mirror the defaults the original tunnel form uses when a node is selected:
 * entry {nodeId,chainType:1}; relay/exit {nodeId,chainType:2|3,protocol,strategy} inheriting the
 * group's first member (weighted groups get "w:1"); an emptied relay keeps a nodeId -1 placeholder. */
export type TopologyStageRef = {
  role: "entry" | "chain" | "exit";
  index: number;
};
export type TopologyEdit =
  | { kind: "add"; stage: TopologyStageRef; nodeId: number }
  | { kind: "remove"; stage: TopologyStageRef; nodeId: number }
  | {
      kind: "transfer";
      from: TopologyStageRef;
      to: TopologyStageRef;
      nodeId: number;
    }
  | { kind: "addHop"; at: number }
  | { kind: "removeHop"; index: number };
const EDIT_KINDS = new Set([
  "add",
  "remove",
  "transfer",
  "addHop",
  "removeHop",
]);

export function isTopologyEdit(action: TopologyMove): action is TopologyEdit {
  return EDIT_KINDS.has(action.kind);
}
export function sameStage(a: TopologyStageRef, b: TopologyStageRef): boolean {
  return a.role === b.role && a.index === b.index;
}
/** Members of a stage, or null when the stage does not exist for this draft. */
export function topologyStageMembers<T extends TopologyMember>(
  draft: TopologyDraft<T>,
  ref: TopologyStageRef,
): T[] | null {
  if (!Number.isInteger(ref.index)) return null;
  if (ref.role === "entry") return ref.index === 0 ? draft.inNodeId : null;
  if (draft.type !== 2) return null;
  if (ref.role === "exit")
    return ref.index === 0 ? (draft.outNodeId ?? []) : null;
  const groups = draft.chainNodes ?? [];

  return ref.index >= 0 && ref.index < groups.length ? groups[ref.index] : null;
}
/** nodeId → label of the stage that already uses it (real members only). */
export function topologyNodeUsage(draft: TopologyDraft): Map<number, string> {
  const used = new Map<number, string>();

  for (const stage of topologyStages(draft))
    for (const m of stage.members)
      if (m.nodeId > 0 && !used.has(m.nodeId)) used.set(m.nodeId, stage.label);

  return used;
}
const PLACEHOLDER_ID = -1;
const isWeighted = (s?: string) => !!s?.startsWith("w:");
const hasNat = (m: TopologyMember) => !!(m.dialIp || m.dialPort || m.listenIp);

function newMember(
  ref: TopologyStageRef,
  group: TopologyMember[],
  nodeId: number,
  carry?: TopologyMember,
): TopologyMember {
  if (ref.role === "entry") return { nodeId, chainType: 1 } as TopologyMember;
  const first = group[0];
  const member = {
    nodeId,
    chainType: ref.role === "chain" ? 2 : 3,
    protocol: first?.protocol || "tls",
    strategy: isWeighted(first?.strategy) ? "w:1" : first?.strategy || "round",
  } as TopologyMember;

  if (carry && hasNat(carry)) {
    member.dialIp = carry.dialIp;
    member.dialPort = carry.dialPort;
    member.listenIp = carry.listenIp;
    member.port = carry.port;
  }

  return member;
}
function placeholder(group: TopologyMember[]): TopologyMember {
  const first = group[0];

  return {
    nodeId: PLACEHOLDER_ID,
    chainType: 2,
    protocol: first?.protocol || "tls",
    strategy: isWeighted(first?.strategy) ? "w:1" : first?.strategy || "round",
  } as TopologyMember;
}
function withStage<D extends TopologyDraft>(
  draft: D,
  ref: TopologyStageRef,
  members: TopologyMember[],
): D {
  if (ref.role === "entry") return { ...draft, inNodeId: members };
  if (ref.role === "exit") return { ...draft, outNodeId: members };

  return {
    ...draft,
    chainNodes: (draft.chainNodes ?? []).map((g, i) =>
      i === ref.index ? members : g,
    ),
  };
}
function addTo<D extends TopologyDraft>(
  draft: D,
  ref: TopologyStageRef,
  nodeId: number,
  carry?: TopologyMember,
): D {
  const members = topologyStageMembers(draft, ref);

  if (!members) return draft;

  return withStage(draft, ref, [
    ...members.filter((m) => m.nodeId > 0),
    newMember(ref, members, nodeId, carry),
  ]);
}
function removeFrom<D extends TopologyDraft>(
  draft: D,
  ref: TopologyStageRef,
  nodeId: number,
): D {
  const members = topologyStageMembers(draft, ref);

  if (!members || !members.some((m) => m.nodeId === nodeId)) return draft;
  const rest = members.filter((m) => m.nodeId > 0 && m.nodeId !== nodeId);

  return withStage(
    draft,
    ref,
    rest.length || ref.role !== "chain" ? rest : [placeholder(members)],
  );
}
/** Pure structural edit. Returns the same draft object when the edit is invalid. */
export function applyTopologyEdit<D extends TopologyDraft>(
  draft: D,
  edit: TopologyEdit,
): D {
  const validId = (id: number) => Number.isInteger(id) && id > 0;

  switch (edit.kind) {
    case "add": {
      if (!validId(edit.nodeId) || topologyNodeUsage(draft).has(edit.nodeId))
        return draft;

      return addTo(draft, edit.stage, edit.nodeId);
    }
    case "remove": {
      if (!validId(edit.nodeId)) return draft;

      return removeFrom(draft, edit.stage, edit.nodeId);
    }
    case "transfer": {
      if (!validId(edit.nodeId) || sameStage(edit.from, edit.to)) return draft;
      const source = topologyStageMembers(draft, edit.from),
        target = topologyStageMembers(draft, edit.to);
      const member = source?.find((m) => m.nodeId === edit.nodeId);

      if (!member || !target || target.some((m) => m.nodeId === edit.nodeId))
        return draft;
      const carry = edit.from.role !== "entry" ? member : undefined;

      return addTo(
        removeFrom(draft, edit.from, edit.nodeId),
        edit.to,
        edit.nodeId,
        carry,
      );
    }
    case "addHop": {
      const groups = draft.chainNodes ?? [];

      if (
        draft.type !== 2 ||
        !Number.isInteger(edit.at) ||
        edit.at < 0 ||
        edit.at > groups.length
      )
        return draft;
      const next = groups.slice();

      next.splice(edit.at, 0, [placeholder([])]);

      return { ...draft, chainNodes: next };
    }
    case "removeHop": {
      const groups = draft.chainNodes ?? [];

      if (
        draft.type !== 2 ||
        !Number.isInteger(edit.index) ||
        edit.index < 0 ||
        edit.index >= groups.length
      )
        return draft;
      if (groups[edit.index].some((m) => m.nodeId > 0)) return draft;

      return {
        ...draft,
        chainNodes: groups.filter((_, i) => i !== edit.index),
      };
    }
  }
}
