import type {
  ForwardApiItem,
  NodeApiItem,
  TunnelApiItem,
  TunnelChainNodePayload,
  TunnelQualityApiItem,
  TunnelQualityChainDetailsApiItem,
} from "@/api/types";

/**
 * 链路画布的数据层：把「转发规则 → 隧道 → 节点」展开成一张有向图。
 * 纯函数，不依赖 React，方便在页面里 useMemo。
 */

export type NodeRole = "entry" | "relay" | "exit";

export interface GraphNode {
  key: string;
  kind: "node" | "target";
  nodeId?: number;
  name: string;
  ips: string[];
  version?: string;
  online: boolean;
  roles: Set<NodeRole>;
  forwardIds: Set<number>;
  tunnelIds: Set<number>;
  /** 经过该节点的规则累计流量（字节，上行+下行）。 */
  traffic: number;
  /** 经过该节点的规则实时速率（字节/秒），没有采样时为 undefined。 */
  rate?: number;
  /** 折叠卡片「+N 个目标」：被折叠的目标地址，以及它挂在哪个节点后面。 */
  members?: string[];
  groupFrom?: string;
}

export interface GraphEdge {
  key: string;
  from: string;
  to: string;
  tunnelIds: Set<number>;
  forwardIds: Set<number>;
  names: string[];
  direct: boolean;
  toTarget: boolean;
  active: boolean;
  traffic: number;
  rate?: number;
  latency?: number;
  loss?: number;
  error?: string;
}

export interface RulePath {
  forward: ForwardApiItem;
  tunnel?: TunnelApiItem;
  stages: string[][];
  targets: string[];
  nodeKeys: Set<string>;
  edgeKeys: Set<string>;
}

export interface TopologyGraph {
  nodes: Map<string, GraphNode>;
  edges: Map<string, GraphEdge>;
  standby: GraphNode[];
  rules: RulePath[];
}

const nodeKey = (id: number) => `n:${id}`;
const targetKey = (addr: string) => `t:${addr}`;

export function splitTargets(remoteAddr?: string): string[] {
  if (!remoteAddr) return [];
  const seen = new Set<string>();

  return remoteAddr
    .split(/[\s,;]+/)
    .map((item) => item.trim())
    .filter((item) => {
      if (!item || seen.has(item)) return false;
      seen.add(item);

      return true;
    });
}

function nodeIps(node?: NodeApiItem): string[] {
  if (!node) return [];
  const raw = [node.serverIpV4, node.serverIpV6, node.serverIp];
  const out: string[] = [];

  for (const value of raw) {
    if (typeof value !== "string") continue;
    for (const ip of value.split(/[\s,]+/)) {
      if (ip && !out.includes(ip)) out.push(ip);
    }
  }

  return out;
}

function memberIds(list?: TunnelChainNodePayload[]): number[] {
  if (!Array.isArray(list)) return [];
  const ids: number[] = [];

  for (const item of list) {
    const id = Number(item?.nodeId);

    if (Number.isFinite(id) && id > 0 && !ids.includes(id)) ids.push(id);
  }

  return ids;
}

/** 隧道的阶段：入口 → 中转… → 出口（端口转发只有入口）。 */
export function tunnelStages(tunnel: TunnelApiItem): number[][] {
  const stages: number[][] = [];
  const entry = memberIds(tunnel.inNodeId);

  if (entry.length === 0 && tunnel.entryNodeId) {
    entry.push(Number(tunnel.entryNodeId));
  }
  if (entry.length) stages.push(entry);
  if (Number(tunnel.type) !== 2) return stages;

  for (const hop of tunnel.chainNodes || []) {
    const ids = memberIds(hop);

    if (ids.length) stages.push(ids);
  }

  const exit = memberIds(tunnel.outNodeId);

  if (exit.length === 0 && tunnel.exitNodeId) {
    exit.push(Number(tunnel.exitNodeId));
  }
  if (exit.length) stages.push(exit);

  return stages;
}

interface HopQuality {
  latency?: number;
  loss?: number;
  error?: string;
}

function parseQuality(items: TunnelQualityApiItem[]): Map<string, HopQuality> {
  const map = new Map<string, HopQuality>();

  for (const item of items) {
    let details: TunnelQualityChainDetailsApiItem | null = null;

    if (item.chainDetails) {
      try {
        details = JSON.parse(
          item.chainDetails,
        ) as TunnelQualityChainDetailsApiItem;
      } catch {
        details = null;
      }
    }
    const hops = details?.candidateHops?.length
      ? details.candidateHops
      : (details?.primaryPath ?? []);

    for (const hop of hops) {
      const to =
        "toRole" in hop && hop.toRole === "target"
          ? targetKey(`${hop.targetIp ?? ""}:${hop.targetPort ?? ""}`)
          : nodeKey(hop.toNodeId);
      const key = `${item.tunnelId}|${nodeKey(hop.fromNodeId)}|${to}`;
      const errorMessage =
        "errorMessage" in hop
          ? (hop.errorMessage as string | undefined)
          : undefined;

      map.set(key, {
        latency: hop.latency > 0 ? hop.latency : undefined,
        loss: hop.loss,
        error: errorMessage || undefined,
      });
    }
    // 只有入口→出口两段且没有逐跳数据时，用整体延迟兜底。
    if (!hops.length && item.success && item.entryToExitLatency > 0) {
      map.set(`${item.tunnelId}|*`, {
        latency: item.entryToExitLatency,
        loss: item.entryToExitLoss,
      });
    }
  }

  return map;
}

export function buildTopologyGraph(input: {
  forwards: ForwardApiItem[];
  tunnels: TunnelApiItem[];
  nodes: NodeApiItem[];
  quality: TunnelQualityApiItem[];
  showTargets: boolean;
  /** 每条规则的实时速率（字节/秒），由页面根据两次同步之间的流量差计算。 */
  rates?: Map<number, number>;
  /** 每个节点后面最多直接画几个目标地址，其余折叠成「+N 个目标」。0 或不传表示不折叠。 */
  maxTargetsPerNode?: number;
  /** 已展开的折叠组（按所属节点 key）。 */
  expandedGroups?: Set<string>;
  /** 是否列出未加入链路的待命节点（筛选时关闭）。默认 true。 */
  includeStandby?: boolean;
}): TopologyGraph {
  const nodeById = new Map(input.nodes.map((node) => [Number(node.id), node]));
  const tunnelById = new Map(input.tunnels.map((t) => [Number(t.id), t]));
  const quality = parseQuality(input.quality);
  const nodes = new Map<string, GraphNode>();
  const edges = new Map<string, GraphEdge>();
  const rules: RulePath[] = [];
  const rates = input.rates ?? new Map<number, number>();
  const flowOf = (forward: ForwardApiItem) =>
    Number(forward.inFlow || 0) + Number(forward.outFlow || 0);
  const account = (
    item: { forwardIds: Set<number>; traffic: number; rate?: number },
    forward: ForwardApiItem,
  ) => {
    const id = Number(forward.id);

    if (item.forwardIds.has(id)) return;
    item.forwardIds.add(id);
    item.traffic += flowOf(forward);
    const rate = rates.get(id);

    if (rate !== undefined) item.rate = (item.rate ?? 0) + rate;
  };

  const ensureNode = (id: number): GraphNode => {
    const key = nodeKey(id);
    let item = nodes.get(key);

    if (!item) {
      const raw = nodeById.get(id);

      item = {
        key,
        kind: "node",
        nodeId: id,
        name: raw?.name || `节点 #${id}`,
        ips: nodeIps(raw),
        version: typeof raw?.version === "string" ? raw.version : undefined,
        online: Number(raw?.status) === 1,
        roles: new Set(),
        forwardIds: new Set(),
        tunnelIds: new Set(),
        traffic: 0,
      };
      nodes.set(key, item);
    }

    return item;
  };

  const ensureTarget = (addr: string): GraphNode => {
    const key = targetKey(addr);
    let item = nodes.get(key);

    if (!item) {
      item = {
        key,
        kind: "target",
        name: addr,
        ips: [],
        online: true,
        roles: new Set(),
        forwardIds: new Set(),
        tunnelIds: new Set(),
        traffic: 0,
      };
      nodes.set(key, item);
    }

    return item;
  };

  const addEdge = (
    from: string,
    to: string,
    forward: ForwardApiItem,
    tunnel: TunnelApiItem,
    toTarget: boolean,
    twoStage: boolean,
  ): string => {
    const key = `${from}>${to}`;
    let edge = edges.get(key);

    if (!edge) {
      edge = {
        key,
        from,
        to,
        tunnelIds: new Set(),
        forwardIds: new Set(),
        names: [],
        direct: false,
        toTarget,
        active: false,
        traffic: 0,
      };
      edges.set(key, edge);
    }
    const direct = Number(tunnel.type) !== 2;
    const name = toTarget
      ? direct
        ? "直转"
        : "落地"
      : tunnel.name || `隧道 #${tunnel.id}`;

    edge.tunnelIds.add(Number(tunnel.id));
    account(edge, forward);
    if (!edge.names.includes(name)) edge.names.push(name);
    edge.direct = edge.direct || direct;
    if (Number(forward.status) === 1 && Number(tunnel.status) === 1) {
      edge.active = true;
    }

    const hop =
      quality.get(`${tunnel.id}|${from}|${to}`) ??
      (twoStage && !toTarget ? quality.get(`${tunnel.id}|*`) : undefined);

    if (hop) {
      if (hop.latency !== undefined) {
        edge.latency =
          edge.latency === undefined
            ? hop.latency
            : Math.min(edge.latency, hop.latency);
      }
      if (hop.loss !== undefined) edge.loss = hop.loss;
      if (hop.error) edge.error = hop.error;
    }

    return key;
  };

  for (const forward of input.forwards) {
    const tunnel = tunnelById.get(Number(forward.tunnelId));
    const targets = splitTargets(forward.remoteAddr);
    const rule: RulePath = {
      forward,
      tunnel,
      stages: [],
      targets,
      nodeKeys: new Set(),
      edgeKeys: new Set(),
    };

    rules.push(rule);
    if (!tunnel) continue;

    const stages = tunnelStages(tunnel);
    const lastIndex = stages.length - 1;

    stages.forEach((ids, index) => {
      const keys: string[] = [];

      for (const id of ids) {
        const node = ensureNode(id);

        account(node, forward);
        node.tunnelIds.add(Number(tunnel.id));
        if (index === 0) node.roles.add("entry");
        else if (index === lastIndex) node.roles.add("exit");
        else node.roles.add("relay");
        keys.push(node.key);
        rule.nodeKeys.add(node.key);
      }
      rule.stages.push(keys);
    });

    for (let i = 0; i < rule.stages.length - 1; i += 1) {
      for (const from of rule.stages[i]) {
        for (const to of rule.stages[i + 1]) {
          if (from === to) continue;
          rule.edgeKeys.add(
            addEdge(from, to, forward, tunnel, false, rule.stages.length === 2),
          );
        }
      }
    }

    if (input.showTargets && rule.stages.length) {
      const last = rule.stages[rule.stages.length - 1];

      for (const addr of targets) {
        const target = ensureTarget(addr);

        account(target, forward);
        target.tunnelIds.add(Number(tunnel.id));
        rule.nodeKeys.add(target.key);
        for (const from of last) {
          rule.edgeKeys.add(
            addEdge(from, target.key, forward, tunnel, true, false),
          );
        }
      }
    }
  }

  if (input.maxTargetsPerNode && input.maxTargetsPerNode > 0) {
    collapseTargets(
      { nodes, edges, rules },
      input.maxTargetsPerNode,
      input.expandedGroups ?? new Set(),
      new Map(input.forwards.map((f) => [Number(f.id), f])),
      account,
    );
  }

  // 节点离线 → 相邻链路标红
  for (const edge of edges.values()) {
    const a = nodes.get(edge.from);
    const b = nodes.get(edge.to);

    if (!edge.error && ((a && !a.online) || (b && !b.online))) {
      edge.error = "节点离线";
    }
  }

  const standby: GraphNode[] = [];

  for (const raw of input.includeStandby === false ? [] : input.nodes) {
    const key = nodeKey(Number(raw.id));

    if (nodes.has(key)) continue;
    standby.push({
      key,
      kind: "node",
      nodeId: Number(raw.id),
      name: raw.name || `节点 #${raw.id}`,
      ips: nodeIps(raw),
      version: typeof raw.version === "string" ? raw.version : undefined,
      online: Number(raw.status) === 1,
      roles: new Set(),
      forwardIds: new Set(),
      tunnelIds: new Set(),
      traffic: 0,
    });
  }

  return { nodes, edges, standby, rules };
}

export const groupKey = (from: string) => `g:${from}`;

/**
 * 某个节点后面的目标地址超过 limit 个时，只保留流量最大的前 limit-1 个，
 * 其余合并成一张「+N 个目标」卡片（展开后恢复原样）。
 */
function collapseTargets(
  graph: Pick<TopologyGraph, "nodes" | "edges" | "rules">,
  limit: number,
  expanded: Set<string>,
  forwardById: Map<number, ForwardApiItem>,
  account: (
    item: { forwardIds: Set<number>; traffic: number; rate?: number },
    forward: ForwardApiItem,
  ) => void,
) {
  const { nodes, edges, rules } = graph;
  const byFrom = new Map<string, GraphEdge[]>();

  for (const edge of edges.values()) {
    if (!edge.toTarget) continue;
    const list = byFrom.get(edge.from) ?? [];

    list.push(edge);
    byFrom.set(edge.from, list);
  }

  /** 旧连线 key → 折叠后的新连线 key */
  const remapEdge = new Map<string, string>();

  for (const [from, list] of byFrom) {
    if (list.length <= limit || expanded.has(from)) continue;
    list.sort(
      (a, b) =>
        b.traffic - a.traffic ||
        (nodes.get(a.to)?.name ?? "").localeCompare(
          nodes.get(b.to)?.name ?? "",
        ),
    );
    const hidden = list.slice(Math.max(1, limit - 1));
    const gKey = groupKey(from);
    const group: GraphNode = {
      key: gKey,
      kind: "target",
      name: `+${hidden.length} 个目标`,
      ips: [],
      online: true,
      roles: new Set(),
      forwardIds: new Set(),
      tunnelIds: new Set(),
      traffic: 0,
      members: [],
      groupFrom: from,
    };
    const gEdgeKey = `${from}>${gKey}`;
    const gEdge: GraphEdge = {
      key: gEdgeKey,
      from,
      to: gKey,
      tunnelIds: new Set(),
      forwardIds: new Set(),
      names: [],
      direct: false,
      toTarget: true,
      active: false,
      traffic: 0,
    };

    for (const edge of hidden) {
      const target = nodes.get(edge.to);

      if (target) group.members!.push(target.name);
      edge.tunnelIds.forEach((id) => {
        group.tunnelIds.add(id);
        gEdge.tunnelIds.add(id);
      });
      edge.forwardIds.forEach((id) => {
        const forward = forwardById.get(id);

        if (!forward) return;
        account(group, forward);
        account(gEdge, forward);
      });
      for (const name of edge.names)
        if (!gEdge.names.includes(name)) gEdge.names.push(name);
      gEdge.direct = gEdge.direct || edge.direct;
      gEdge.active = gEdge.active || edge.active;
      if (edge.error && !gEdge.error) gEdge.error = edge.error;
      if (edge.latency !== undefined) {
        gEdge.latency =
          gEdge.latency === undefined
            ? edge.latency
            : Math.min(gEdge.latency, edge.latency);
      }
      edges.delete(edge.key);
      remapEdge.set(edge.key, gEdgeKey);
    }
    nodes.set(gKey, group);
    edges.set(gEdgeKey, gEdge);
  }

  if (!remapEdge.size) return;

  // 没有任何连线指向的目标地址卡片删掉
  const reachable = new Set<string>();

  for (const edge of edges.values()) reachable.add(edge.to);
  for (const node of [...nodes.values()]) {
    if (node.kind === "target" && !node.members && !reachable.has(node.key)) {
      nodes.delete(node.key);
    }
  }

  for (const rule of rules) {
    let touched = false;

    for (const key of [...rule.edgeKeys]) {
      const next = remapEdge.get(key);

      if (!next) continue;
      rule.edgeKeys.delete(key);
      rule.edgeKeys.add(next);
      rule.nodeKeys.add(edges.get(next)!.to);
      touched = true;
    }
    if (!touched) continue;
    for (const key of [...rule.nodeKeys]) {
      if (!nodes.has(key)) rule.nodeKeys.delete(key);
    }
  }
}

/* ------------------------------------------------------------------ */
/* 布局：分层（最长路径）+ 重心排序                                    */
/* ------------------------------------------------------------------ */

export const NODE_W = 264;
export const NODE_H = 118;
export const TARGET_W = 224;
export const TARGET_H = 58;
const COL_W = 420;
const ROW_H = 150;
const LEFT = 60;
const TOP = 60;

export interface Box {
  x: number;
  y: number;
  w: number;
  h: number;
}

export interface TopologyLayout {
  boxes: Map<string, Box>;
  divider: { x1: number; x2: number; y: number } | null;
}

export function layoutTopology(graph: TopologyGraph): TopologyLayout {
  const preds = new Map<string, string[]>();

  for (const edge of graph.edges.values()) {
    const list = preds.get(edge.to) ?? [];

    list.push(edge.from);
    preds.set(edge.to, list);
  }

  const layer = new Map<string, number>();
  const visiting = new Set<string>();
  const depth = (key: string): number => {
    const known = layer.get(key);

    if (known !== undefined) return known;
    if (visiting.has(key)) return 0;
    visiting.add(key);
    let d = 0;

    for (const p of preds.get(key) ?? []) d = Math.max(d, depth(p) + 1);
    visiting.delete(key);
    layer.set(key, d);

    return d;
  };

  // 目标地址紧跟在最后一跳之后，避免连线穿过中间列的节点卡片。
  for (const node of graph.nodes.values()) depth(node.key);

  const columns: string[][] = [];

  for (const node of graph.nodes.values()) {
    const l = layer.get(node.key) ?? 0;

    (columns[l] ??= []).push(node.key);
  }
  for (let i = 0; i < columns.length; i += 1) columns[i] ??= [];

  // 重心排序：按前驱在上一列中的平均位置排序，减少交叉。
  const indexOf = new Map<string, number>();
  const reindex = () =>
    columns.forEach((col) => col.forEach((key, i) => indexOf.set(key, i)));

  reindex();
  for (let pass = 0; pass < 2; pass += 1) {
    for (let l = 1; l < columns.length; l += 1) {
      const score = (key: string) => {
        const ps = (preds.get(key) ?? []).filter((p) => indexOf.has(p));

        if (!ps.length) return indexOf.get(key) ?? 0;

        return (
          ps.reduce((sum, p) => sum + (indexOf.get(p) ?? 0), 0) / ps.length
        );
      };

      columns[l] = [...columns[l]].sort((a, b) => score(a) - score(b));
      reindex();
    }
  }

  const boxes = new Map<string, Box>();
  const maxRows = Math.max(0, ...columns.map((col) => col.length));

  columns.forEach((col, l) => {
    const offset = ((maxRows - col.length) * ROW_H) / 2;

    col.forEach((key, i) => {
      const node = graph.nodes.get(key);
      const isTarget = node?.kind === "target";
      const y = TOP + offset + i * ROW_H;

      boxes.set(key, {
        x: LEFT + l * COL_W,
        y: isTarget ? y + (NODE_H - TARGET_H) / 2 : y,
        w: isTarget ? TARGET_W : NODE_W,
        h: isTarget ? TARGET_H : NODE_H,
      });
    });
  });

  let divider: TopologyLayout["divider"] = null;

  if (graph.standby.length) {
    const cols = Math.max(columns.length, 3);
    const perRow = Math.max(3, Math.min(cols, 5));
    const dividerY = maxRows ? TOP + maxRows * ROW_H + 20 : TOP;

    divider = {
      x1: LEFT - 20,
      x2: LEFT + (Math.max(cols, perRow) - 1) * COL_W + NODE_W + 20,
      y: dividerY,
    };
    graph.standby.forEach((node, i) => {
      boxes.set(node.key, {
        x: LEFT + (i % perRow) * COL_W,
        y: dividerY + 56 + Math.floor(i / perRow) * ROW_H,
        w: NODE_W,
        h: NODE_H,
      });
    });
  }

  return { boxes, divider };
}

export function boundsOf(
  boxes: Iterable<Box>,
  divider?: TopologyLayout["divider"],
) {
  let minX = Infinity;
  let minY = Infinity;
  let maxX = -Infinity;
  let maxY = -Infinity;

  for (const b of boxes) {
    minX = Math.min(minX, b.x);
    minY = Math.min(minY, b.y);
    maxX = Math.max(maxX, b.x + b.w);
    maxY = Math.max(maxY, b.y + b.h);
  }
  if (divider) {
    minX = Math.min(minX, divider.x1);
    maxX = Math.max(maxX, divider.x2);
    minY = Math.min(minY, divider.y - 20);
  }
  if (!Number.isFinite(minX)) return { minX: 0, minY: 0, maxX: 800, maxY: 400 };

  return { minX, minY, maxX, maxY };
}

/** 三次贝塞尔：从左框右侧中点到右框左侧中点。 */
export function edgeGeometry(a: Box, b: Box) {
  const forward = b.x >= a.x + a.w - 1;
  const x1 = forward ? a.x + a.w : a.x + a.w / 2;
  const y1 = forward ? a.y + a.h / 2 : a.y + a.h;
  const x2 = forward ? b.x : b.x + b.w / 2;
  const y2 = forward ? b.y + b.h / 2 : b.y;
  let c1x: number;
  let c1y: number;
  let c2x: number;
  let c2y: number;

  if (forward) {
    const dx = Math.max(60, (x2 - x1) * 0.5);

    c1x = x1 + dx;
    c1y = y1;
    c2x = x2 - dx;
    c2y = y2;
  } else {
    const dy = Math.max(80, Math.abs(y2 - y1) * 0.5);

    c1x = x1;
    c1y = y1 + dy;
    c2x = x2;
    c2y = y2 - dy;
  }
  const mx = 0.125 * x1 + 0.375 * c1x + 0.375 * c2x + 0.125 * x2;
  const my = 0.125 * y1 + 0.375 * c1y + 0.375 * c2y + 0.125 * y2;

  return {
    d: `M ${x1} ${y1} C ${c1x} ${c1y}, ${c2x} ${c2y}, ${x2} ${y2}`,
    mx,
    my,
  };
}

/** 延迟或丢包超过这个值，连线显示为「偏慢」（黄色）。 */
export const SLOW_LATENCY_MS = 150;
export const SLOW_LOSS_PERCENT = 5;

export type EdgeState = "error" | "slow" | "active" | "idle";

export function isSlowEdge(edge: GraphEdge): boolean {
  return (
    (edge.latency !== undefined && edge.latency >= SLOW_LATENCY_MS) ||
    (edge.loss !== undefined && edge.loss >= SLOW_LOSS_PERCENT)
  );
}

/** 优先级：异常 > 偏慢 > 运行中 > 已暂停。暂停的链路不提示偏慢。 */
export function edgeState(edge: GraphEdge): EdgeState {
  if (edge.error) return "error";
  if (!edge.active) return "idle";

  return isSlowEdge(edge) ? "slow" : "active";
}

export function edgeLabel(edge: GraphEdge): string {
  const base =
    edge.names.length > 1
      ? `${edge.names[0]} +${edge.names.length - 1}`
      : edge.names[0];
  const latency =
    edge.latency !== undefined ? ` · ${Math.round(edge.latency)}ms` : "";
  const loss =
    edge.loss !== undefined && edge.loss > 0
      ? ` · 丢包 ${Number(edge.loss.toFixed(1))}%`
      : "";

  return `${base ?? ""}${latency}${loss}`;
}

export function edgeTitle(edge: GraphEdge): string {
  const lines = [edge.names.join(" / ")];

  if (edge.latency !== undefined)
    lines.push(`延迟 ${Math.round(edge.latency)} ms`);
  if (edge.loss !== undefined)
    lines.push(`丢包 ${Number(edge.loss.toFixed(1))}%`);
  if (edge.error) lines.push(`异常：${edge.error}`);
  else if (isSlowEdge(edge)) {
    lines.push(
      `偏慢（延迟 ≥ ${SLOW_LATENCY_MS}ms 或丢包 ≥ ${SLOW_LOSS_PERCENT}%）`,
    );
  }
  lines.push(`${edge.forwardIds.size} 条规则经过`);

  return lines.join("\n");
}

export function rulePathText(rule: RulePath, graph: TopologyGraph): string {
  if (!rule.tunnel) return "隧道不存在或已删除";
  const parts = rule.stages.map((keys) =>
    keys.map((key) => graph.nodes.get(key)?.name ?? key).join(" / "),
  );

  if (rule.targets.length) {
    parts.push(
      rule.targets.length > 1
        ? `${rule.targets[0]} 等 ${rule.targets.length} 个`
        : rule.targets[0],
    );
  }

  return parts.join(" → ");
}
