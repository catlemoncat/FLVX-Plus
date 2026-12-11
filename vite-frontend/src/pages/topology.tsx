import type {
  ForwardApiItem,
  NodeApiItem,
  TunnelApiItem,
  TunnelQualityApiItem,
} from "@/api/types";

import { memo, useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useNavigate } from "react-router-dom";
import toast from "react-hot-toast";
import {
  ChevronsDownUp,
  Globe,
  Layers,
  Maximize2,
  Pause,
  Pencil,
  Play,
  RefreshCw,
  RotateCcw,
  Search,
  Server,
  Stethoscope,
  Waypoints,
  X,
  ZoomIn,
  ZoomOut,
} from "lucide-react";

import {
  type TopologyPositions,
  getTopologyGraph,
  getTopologyLayout,
  pauseForwardService,
  resumeForwardService,
  saveTopologyLayout,
} from "@/api";
import { focusLink } from "@/hooks/useFocusAction";
import { formatTraffic } from "@/utils/traffic";
import {
  type Box,
  type GraphEdge,
  type GraphNode,
  type NodeRole,
  type TopologyLayout,
  boundsOf,
  buildTopologyGraph,
  edgeGeometry,
  edgeLabel,
  edgeState,
  edgeTitle,
  layoutTopology,
  rulePathText,
} from "@/pages/topology/graph";

const LAYOUT_STORAGE_KEY = "flvx:topology-layout";
const TARGETS_STORAGE_KEY = "flvx:topology-show-targets";
const POLL_MS = 15_000;
/** 两次采样间隔太短时速率误差大，不计算。 */
const MIN_RATE_WINDOW_MS = 3_000;
/** 每个节点后面最多直接画几个目标地址，超过的折叠成「+N 个目标」。 */
const MAX_TARGETS_PER_NODE = 4;
/** 拖动结束后多久把布局写回服务器。 */
const LAYOUT_SAVE_DELAY_MS = 800;

const EDGE_COLORS = {
  active: "#22d3ee",
  slow: "#fbbf24",
  idle: "#5b6b80",
  error: "#f87171",
} as const;

type Selection = { type: "rule" | "node" | "edge"; id: string } | null;
type LayoutSync = "loading" | "server" | "saving" | "local";

interface View {
  x: number;
  y: number;
  k: number;
}

type DragState =
  | {
      mode: "pan";
      sx: number;
      sy: number;
      ox: number;
      oy: number;
      moved: boolean;
      /** 按下时落在连线上：没拖动就视为点击该连线。 */
      edgeKey?: string;
    }
  | {
      mode: "node";
      key: string;
      sx: number;
      sy: number;
      ox: number;
      oy: number;
      moved: boolean;
    };

const ROLE_TEXT: Record<NodeRole, string> = {
  entry: "入口",
  relay: "中转",
  exit: "出口",
};

const clamp = (v: number, min: number, max: number) =>
  Math.min(max, Math.max(min, v));

/** 指针已经抬起（或合成事件）时 setPointerCapture 会抛错，忽略即可。 */
function capturePointer(el: Element, pointerId: number) {
  try {
    el.setPointerCapture(pointerId);
  } catch {
    /* 没有可捕获的指针 */
  }
}

function readStoredLayout(): TopologyPositions {
  try {
    const raw = localStorage.getItem(LAYOUT_STORAGE_KEY);

    return raw ? (JSON.parse(raw) as TopologyPositions) : {};
  } catch {
    return {};
  }
}

function writeStoredLayout(positions: TopologyPositions) {
  try {
    localStorage.setItem(LAYOUT_STORAGE_KEY, JSON.stringify(positions));
  } catch {
    /* 存储满了也不影响使用 */
  }
}

function formatTime(date: Date | null) {
  if (!date) return "--:--:--";

  return date.toLocaleTimeString("zh-CN", { hour12: false });
}

function formatRate(bytesPerSecond?: number) {
  if (bytesPerSecond === undefined) return "";

  return `${formatTraffic(bytesPerSecond).replace(/\s+/g, "")}/s`;
}

const forwardFlow = (f: ForwardApiItem) =>
  Number(f.inFlow || 0) + Number(f.outFlow || 0);

const LAYOUT_SYNC_TEXT: Record<LayoutSync, string> = {
  loading: "布局读取中",
  server: "布局已同步",
  saving: "布局保存中…",
  local: "布局仅保存在本机",
};

export default function TopologyPage() {
  const navigate = useNavigate();

  const [scope, setScope] = useState<"all" | "own">("own");
  const [forwards, setForwards] = useState<ForwardApiItem[]>([]);
  const [tunnels, setTunnels] = useState<TunnelApiItem[]>([]);
  const [nodes, setNodes] = useState<NodeApiItem[]>([]);
  const [quality, setQuality] = useState<TunnelQualityApiItem[]>([]);
  const [loading, setLoading] = useState(true);
  const [refreshing, setRefreshing] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [lastSync, setLastSync] = useState<Date | null>(null);
  const [showTargets, setShowTargets] = useState(
    () => localStorage.getItem(TARGETS_STORAGE_KEY) !== "0",
  );
  const [selection, setSelection] = useState<Selection>(null);
  const [search, setSearch] = useState("");
  const [tunnelFilter, setTunnelFilter] = useState("");
  const [userFilter, setUserFilter] = useState("");
  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(new Set());
  const [overrides, setOverrides] =
    useState<TopologyPositions>(readStoredLayout);
  const [layoutSync, setLayoutSync] = useState<LayoutSync>("loading");
  const [view, setView] = useState<View>({ x: 0, y: 0, k: 1 });
  const [viewSize, setViewSize] = useState({ w: 0, h: 0 });
  const [panelOpen, setPanelOpen] = useState(true);
  const [rates, setRates] = useState<Map<number, number>>(new Map());
  const [busyRuleId, setBusyRuleId] = useState<number | null>(null);

  const isAdmin = scope === "all";
  const viewportRef = useRef<HTMLDivElement>(null);
  const dragRef = useRef<DragState | null>(null);
  const fittedRef = useRef(false);
  const sampleRef = useRef<{ at: number; flows: Map<number, number> } | null>(
    null,
  );
  const overridesRef = useRef(overrides);
  const saveTimerRef = useRef<number | null>(null);
  const frameRef = useRef<number | null>(null);
  const pendingFrameRef = useRef<(() => void) | null>(null);
  const boxCacheRef = useRef(new Map<string, Box>());

  overridesRef.current = overrides;

  /* ---------------------------- 数据 ---------------------------- */

  const load = useCallback(async (silent = false) => {
    if (silent) setRefreshing(true);
    try {
      const res = await getTopologyGraph();

      if (res.code !== 0 || !res.data) {
        setError(res.msg || "数据加载失败，请稍后重试");

        return;
      }
      const data = res.data;
      const f = Array.isArray(data.forwards) ? data.forwards : [];
      // 实时速率 = 两次同步之间的累计流量差 / 时间差
      const now = Date.now();
      const flows = new Map(
        f.map((item) => [Number(item.id), forwardFlow(item)]),
      );
      const prev = sampleRef.current;

      if (prev && now - prev.at >= MIN_RATE_WINDOW_MS) {
        const seconds = (now - prev.at) / 1000;
        const next = new Map<number, number>();

        flows.forEach((total, id) => {
          const before = prev.flows.get(id);

          // 流量被重置（变小）或新规则时没有可比的基准，跳过
          if (before !== undefined && total >= before) {
            next.set(id, (total - before) / seconds);
          }
        });
        setRates(next);
        sampleRef.current = { at: now, flows };
      } else if (!prev) {
        sampleRef.current = { at: now, flows };
      }
      setScope(data.scope === "all" ? "all" : "own");
      setForwards(f);
      setTunnels(Array.isArray(data.tunnels) ? data.tunnels : []);
      setNodes(Array.isArray(data.nodes) ? data.nodes : []);
      setQuality(Array.isArray(data.quality) ? data.quality : []);
      setError(null);
      setLastSync(new Date());
    } catch {
      setError("数据加载失败，请稍后重试");
    } finally {
      setLoading(false);
      setRefreshing(false);
    }
  }, []);

  useEffect(() => {
    void load();
    const timer = window.setInterval(() => {
      if (document.visibilityState === "visible") void load(true);
    }, POLL_MS);

    return () => window.clearInterval(timer);
  }, [load]);

  /* ---------------------------- 布局同步（服务器优先，本机兜底） ---------------------------- */

  useEffect(() => {
    let cancelled = false;

    (async () => {
      try {
        const res = await getTopologyLayout();

        if (cancelled) return;
        if (res.code !== 0 || !res.data) {
          setLayoutSync("local");

          return;
        }
        const remote = res.data.positions ?? {};

        if (Object.keys(remote).length) {
          writeStoredLayout(remote);
          fittedRef.current = false;
          setOverrides(remote);
          setLayoutSync("server");
        } else if (Object.keys(overridesRef.current).length) {
          // 服务器上还没有布局：把本机以前拖好的布局迁移上去
          const saved = await saveTopologyLayout(overridesRef.current);

          if (!cancelled) setLayoutSync(saved.code === 0 ? "server" : "local");
        } else {
          setLayoutSync("server");
        }
      } catch {
        if (!cancelled) setLayoutSync("local");
      }
    })();

    return () => {
      cancelled = true;
    };
  }, []);

  const persistLayout = useCallback((positions: TopologyPositions) => {
    writeStoredLayout(positions);
    if (saveTimerRef.current) window.clearTimeout(saveTimerRef.current);
    setLayoutSync("saving");
    saveTimerRef.current = window.setTimeout(async () => {
      saveTimerRef.current = null;
      try {
        const res = await saveTopologyLayout(positions);

        setLayoutSync(res.code === 0 ? "server" : "local");
        if (res.code !== 0)
          toast.error(res.msg || "布局保存到服务器失败，已保存在本机");
      } catch {
        setLayoutSync("local");
      }
    }, LAYOUT_SAVE_DELAY_MS);
  }, []);

  useEffect(
    () => () => {
      if (saveTimerRef.current) window.clearTimeout(saveTimerRef.current);
      if (frameRef.current) cancelAnimationFrame(frameRef.current);
    },
    [],
  );

  /* ---------------------------- 筛选 + 图 ---------------------------- */

  const filterActive = Boolean(tunnelFilter || userFilter);
  const visibleForwards = useMemo(
    () =>
      filterActive
        ? forwards.filter(
            (f) =>
              (!tunnelFilter || String(f.tunnelId) === tunnelFilter) &&
              (!userFilter || String(f.userId) === userFilter),
          )
        : forwards,
    [forwards, tunnelFilter, userFilter, filterActive],
  );

  const tunnelOptions = useMemo(() => {
    const used = new Set(forwards.map((f) => Number(f.tunnelId)));

    return tunnels
      .filter((t) => used.has(Number(t.id)))
      .map((t) => ({ value: String(t.id), label: t.name || `隧道 #${t.id}` }));
  }, [forwards, tunnels]);

  const userOptions = useMemo(() => {
    const map = new Map<string, string>();

    for (const f of forwards) {
      if (f.userId === undefined || f.userId === null) continue;
      map.set(
        String(f.userId),
        String(f.userName || `用户 #${String(f.userId)}`),
      );
    }

    return [...map.entries()]
      .map(([value, label]) => ({ value, label }))
      .sort((a, b) => a.label.localeCompare(b.label));
  }, [forwards]);

  const graph = useMemo(
    () =>
      buildTopologyGraph({
        forwards: visibleForwards,
        tunnels,
        nodes,
        quality,
        showTargets,
        rates,
        maxTargetsPerNode: MAX_TARGETS_PER_NODE,
        expandedGroups,
        includeStandby: isAdmin && !filterActive,
      }),
    [
      visibleForwards,
      tunnels,
      nodes,
      quality,
      showTargets,
      rates,
      expandedGroups,
      isAdmin,
      filterActive,
    ],
  );
  const tunnelById = useMemo(
    () => new Map(tunnels.map((t) => [Number(t.id), t])),
    [tunnels],
  );
  const maxEdgeTraffic = useMemo(
    () => Math.max(0, ...[...graph.edges.values()].map((e) => e.traffic)),
    [graph],
  );
  /** 连线粗细按累计流量的对数比例：1.6px（无流量）到 4px（最大）。 */
  const edgeWidth = (edge: GraphEdge) =>
    maxEdgeTraffic > 0
      ? 1.6 + (2.4 * Math.log1p(edge.traffic)) / Math.log1p(maxEdgeTraffic)
      : 1.8;
  const baseLayout = useMemo(() => layoutTopology(graph), [graph]);

  // 位置没变的卡片沿用同一个 Box 对象，拖动时其余卡片和连线不用重绘。
  const boxes = useMemo(() => {
    const cache = boxCacheRef.current;
    const merged = new Map<string, Box>();

    baseLayout.boxes.forEach((box, key) => {
      const o = overrides[key];
      const x = o ? o.x : box.x;
      const y = o ? o.y : box.y;
      const prev = cache.get(key);

      merged.set(
        key,
        prev &&
          prev.x === x &&
          prev.y === y &&
          prev.w === box.w &&
          prev.h === box.h
          ? prev
          : { ...box, x, y },
      );
    });
    boxCacheRef.current = merged;

    return merged;
  }, [baseLayout, overrides]);

  const highlight = useMemo(() => {
    if (!selection) return null;
    const nodeKeys = new Set<string>();
    const edgeKeys = new Set<string>();

    for (const rule of graph.rules) {
      const hit =
        selection.type === "rule"
          ? String(rule.forward.id) === selection.id
          : selection.type === "edge"
            ? rule.edgeKeys.has(selection.id)
            : rule.nodeKeys.has(selection.id);

      if (!hit) continue;
      rule.nodeKeys.forEach((k) => nodeKeys.add(k));
      rule.edgeKeys.forEach((k) => edgeKeys.add(k));
    }
    if (selection.type === "node") nodeKeys.add(selection.id);

    return { nodeKeys, edgeKeys };
  }, [graph, selection]);

  // 筛选变化后，被筛掉的选中项清掉，并重新适配视图
  useEffect(() => {
    fittedRef.current = false;
    setSelection(null);
  }, [tunnelFilter, userFilter]);

  /* ---------------------------- 视图控制 ---------------------------- */

  useEffect(() => {
    const el = viewportRef.current;

    if (!el) return;
    const update = () => {
      const { width, height } = el.getBoundingClientRect();

      setViewSize({ w: width, h: height });
    };

    update();
    const observer = new ResizeObserver(update);

    observer.observe(el);

    return () => observer.disconnect();
  }, []);

  const fitView = useCallback(() => {
    const el = viewportRef.current;

    if (!el) return;
    const { width, height } = el.getBoundingClientRect();
    // 窄屏只适配有链路的部分，待命节点向下平移即可看到，避免整体缩得太小看不清
    const linked = [...boxes.entries()]
      .filter(([key]) => graph.nodes.has(key))
      .map(([, box]) => box);
    const narrow = width < 640 && linked.length > 0;
    const b = narrow
      ? boundsOf(linked)
      : boundsOf(boxes.values(), baseLayout.divider);
    const bw = Math.max(1, b.maxX - b.minX);
    const bh = Math.max(1, b.maxY - b.minY);
    const k = clamp(Math.min((width - 80) / bw, (height - 80) / bh), 0.2, 1.1);

    setView({
      k,
      x: (width - bw * k) / 2 - b.minX * k,
      y: (height - bh * k) / 2 - b.minY * k,
    });
  }, [boxes, baseLayout.divider, graph]);

  useEffect(() => {
    if (!fittedRef.current && !loading && boxes.size > 0) {
      fittedRef.current = true;
      fitView();
    }
  }, [loading, boxes, fitView]);

  const zoomBy = useCallback((factor: number) => {
    const el = viewportRef.current;

    if (!el) return;
    const { width, height } = el.getBoundingClientRect();
    const mx = width / 2;
    const my = height / 2;

    setView((v) => {
      const k = clamp(v.k * factor, 0.2, 2);
      const s = k / v.k;

      return { k, x: mx - (mx - v.x) * s, y: my - (my - v.y) * s };
    });
  }, []);

  useEffect(() => {
    const el = viewportRef.current;

    if (!el) return;
    const onWheel = (event: WheelEvent) => {
      event.preventDefault();
      const rect = el.getBoundingClientRect();
      const mx = event.clientX - rect.left;
      const my = event.clientY - rect.top;

      setView((v) => {
        const k = clamp(v.k * Math.exp(-event.deltaY * 0.0015), 0.2, 2);
        const s = k / v.k;

        return { k, x: mx - (mx - v.x) * s, y: my - (my - v.y) * s };
      });
    };

    el.addEventListener("wheel", onWheel, { passive: false });

    return () => el.removeEventListener("wheel", onWheel);
  }, [loading]);

  /** 小地图点击：把画布中心移到该处。 */
  const centerOn = useCallback(
    (wx: number, wy: number) => {
      setView((v) => ({
        ...v,
        x: viewSize.w / 2 - wx * v.k,
        y: viewSize.h / 2 - wy * v.k,
      }));
    },
    [viewSize],
  );

  const resetLayout = () => {
    // 置空后 boxes 重新计算，适配 effect 会在新布局上再适配一次
    fittedRef.current = false;
    setOverrides({});
    persistLayout({});
  };

  const toggleTargets = () => {
    setShowTargets((prev) => {
      localStorage.setItem(TARGETS_STORAGE_KEY, prev ? "0" : "1");

      return !prev;
    });
  };

  const toggleGroup = (from: string) => {
    setExpandedGroups((prev) => {
      const next = new Set(prev);

      if (next.has(from)) next.delete(from);
      else next.add(from);

      return next;
    });
    setSelection(null);
  };

  /* ---------------------------- 拖拽交互 ---------------------------- */

  /** 每帧最多更新一次，拖动大图时不卡。 */
  const scheduleFrame = (fn: () => void) => {
    pendingFrameRef.current = fn;
    if (frameRef.current !== null) return;
    frameRef.current = requestAnimationFrame(() => {
      frameRef.current = null;
      const pending = pendingFrameRef.current;

      pendingFrameRef.current = null;
      pending?.();
    });
  };

  const cancelFrame = () => {
    if (frameRef.current !== null) cancelAnimationFrame(frameRef.current);
    frameRef.current = null;
    pendingFrameRef.current = null;
  };

  const onPointerDown = (event: React.PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0) return;
    const target = (event.target as HTMLElement).closest<HTMLElement>(
      "[data-node-key]",
    );

    if (target) {
      const key = target.dataset.nodeKey!;
      const box = boxes.get(key);

      if (!box) return;
      dragRef.current = {
        mode: "node",
        key,
        sx: event.clientX,
        sy: event.clientY,
        ox: box.x,
        oy: box.y,
        moved: false,
      };
    } else {
      const edgeEl = (event.target as Element).closest<
        HTMLElement | SVGElement
      >("[data-edge-key]");

      dragRef.current = {
        mode: "pan",
        sx: event.clientX,
        sy: event.clientY,
        ox: view.x,
        oy: view.y,
        moved: false,
        edgeKey: edgeEl?.dataset.edgeKey,
      };
    }
    capturePointer(event.currentTarget, event.pointerId);
  };

  const nodePosition = (
    drag: Extract<DragState, { mode: "node" }>,
    cx: number,
    cy: number,
  ) => ({
    x: Math.round(drag.ox + (cx - drag.sx) / view.k),
    y: Math.round(drag.oy + (cy - drag.sy) / view.k),
  });

  const onPointerMove = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;

    if (!drag) return;
    const dx = event.clientX - drag.sx;
    const dy = event.clientY - drag.sy;

    if (!drag.moved && Math.abs(dx) + Math.abs(dy) < 4) return;
    drag.moved = true;
    if (drag.mode === "pan") {
      scheduleFrame(() =>
        setView((v) => ({ ...v, x: drag.ox + dx, y: drag.oy + dy })),
      );
    } else {
      const pos = nodePosition(drag, event.clientX, event.clientY);

      scheduleFrame(() =>
        setOverrides((prev) => ({ ...prev, [drag.key]: pos })),
      );
    }
  };

  const onPointerUp = (event: React.PointerEvent<HTMLDivElement>) => {
    const drag = dragRef.current;

    dragRef.current = null;
    if (event.currentTarget.hasPointerCapture(event.pointerId)) {
      event.currentTarget.releasePointerCapture(event.pointerId);
    }
    if (!drag) return;
    if (drag.mode === "node") {
      if (drag.moved) {
        cancelFrame();
        const pos = nodePosition(drag, event.clientX, event.clientY);
        const next = { ...overridesRef.current, [drag.key]: pos };

        setOverrides(next);
        persistLayout(next);
      } else {
        setSelection((s) =>
          s?.type === "node" && s.id === drag.key
            ? null
            : { type: "node", id: drag.key },
        );
      }
    } else if (drag.moved) {
      cancelFrame();
      const dx = event.clientX - drag.sx;
      const dy = event.clientY - drag.sy;

      setView((v) => ({ ...v, x: drag.ox + dx, y: drag.oy + dy }));
    } else {
      const edgeKey = drag.edgeKey;

      setSelection((s) =>
        edgeKey && !(s?.type === "edge" && s.id === edgeKey)
          ? { type: "edge", id: edgeKey }
          : null,
      );
    }
  };

  /* ---------------------------- 规则操作 ---------------------------- */

  const toggleRule = async (forward: ForwardApiItem) => {
    const id = Number(forward.id);
    const running = Number(forward.status) === 1;

    setBusyRuleId(id);
    try {
      const res = running
        ? await pauseForwardService(id)
        : await resumeForwardService(id);

      if (res.code === 0) {
        toast.success(
          running ? `已暂停「${forward.name}」` : `已恢复「${forward.name}」`,
        );
        await load(true);
      } else {
        toast.error(res.msg || "操作失败");
      }
    } catch {
      toast.error("操作失败，请稍后重试");
    } finally {
      setBusyRuleId(null);
    }
  };

  /* ---------------------------- 统计/列表 ---------------------------- */

  const stats = useMemo(() => {
    const allNodes = [
      ...[...graph.nodes.values()].filter((n) => n.kind === "node"),
      ...graph.standby,
    ];
    const online = allNodes.filter((n) => n.online).length;
    const running = visibleForwards.filter(
      (f) => Number(f.status) === 1,
    ).length;
    const links = [...graph.edges.values()].filter((e) => !e.toTarget).length;
    let totalRate = 0;

    for (const f of visibleForwards) totalRate += rates.get(Number(f.id)) ?? 0;

    return { online, nodeCount: allNodes.length, running, links, totalRate };
  }, [graph, visibleForwards, rates]);

  const filteredRules = useMemo(() => {
    const q = search.trim().toLowerCase();

    if (!q) return graph.rules;

    return graph.rules.filter((rule) =>
      [
        rule.forward.name,
        rule.forward.tunnelName,
        rule.forward.remoteAddr,
        rule.forward.inPort,
        rule.forward.userName,
      ]
        .filter((v) => v !== undefined && v !== null)
        .some((v) => String(v).toLowerCase().includes(q)),
    );
  }, [graph.rules, search]);

  const selectedNode =
    selection?.type === "node"
      ? (graph.nodes.get(selection.id) ??
        graph.standby.find((n) => n.key === selection.id))
      : undefined;
  const selectedEdge =
    selection?.type === "edge" ? graph.edges.get(selection.id) : undefined;
  const dim = (key: string) =>
    highlight && !highlight.nodeKeys.has(key) ? 0.22 : 1;
  const edgeList = [...graph.edges.values()];
  const nodeList = [...graph.nodes.values()];

  return (
    <div className="flex h-full min-h-0 flex-col gap-3 p-3 lg:p-4">
      {/* 顶部工具栏 */}
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <div className="mr-auto min-w-0">
          <h1 className="flex items-center gap-2 text-lg font-semibold text-foreground">
            <Waypoints className="text-primary" size={18} />
            链路画布
            {!isAdmin && !loading ? (
              <span className="rounded-md bg-primary/10 px-1.5 py-px text-[11px] font-normal text-primary">
                我的规则
              </span>
            ) : null}
          </h1>
          <p className="text-xs text-default-500">
            根据转发规则自动生成 · 每 {POLL_MS / 1000} 秒同步 · 最后同步{" "}
            {formatTime(lastSync)}
            <span
              className={layoutSync === "local" ? "text-warning" : undefined}
              title={
                isAdmin
                  ? "管理员共用一份布局，拖动后其他管理员刷新即可看到"
                  : "布局保存在你的账号下，换设备也一样"
              }
            >
              {" · "}
              {LAYOUT_SYNC_TEXT[layoutSync]}
              {isAdmin && layoutSync === "server" ? "（管理员共享）" : ""}
            </span>
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2 text-xs">
          <StatChip
            label="节点在线"
            value={`${stats.online}/${stats.nodeCount}`}
          />
          <StatChip label="链路" value={String(stats.links)} />
          <StatChip
            label="规则运行"
            value={`${stats.running}/${visibleForwards.length}`}
          />
          {isAdmin && !filterActive ? (
            <StatChip label="待命节点" value={String(graph.standby.length)} />
          ) : null}
          <StatChip
            label="实时速率"
            value={rates.size ? formatRate(stats.totalRate) : "采样中"}
          />
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {tunnelOptions.length > 1 ? (
            <FilterSelect
              allLabel="全部隧道"
              label="按隧道筛选"
              options={tunnelOptions}
              value={tunnelFilter}
              onChange={setTunnelFilter}
            />
          ) : null}
          {isAdmin && userOptions.length > 1 ? (
            <FilterSelect
              allLabel="全部用户"
              label="按用户筛选"
              options={userOptions}
              value={userFilter}
              onChange={setUserFilter}
            />
          ) : null}
          {expandedGroups.size ? (
            <button
              className="flex h-8 items-center gap-1 rounded-lg border border-divider bg-content1 px-2.5 text-xs text-default-600 transition-colors hover:bg-content2"
              title="把展开的目标地址重新折叠"
              type="button"
              onClick={() => setExpandedGroups(new Set())}
            >
              <ChevronsDownUp size={13} />
              收起目标
            </button>
          ) : null}
          <button
            className={`h-8 rounded-lg border px-3 text-xs transition-colors ${
              showTargets
                ? "border-primary/40 bg-primary/10 text-primary"
                : "border-divider bg-content1 text-default-600 hover:bg-content2"
            }`}
            type="button"
            onClick={toggleTargets}
          >
            {showTargets ? "隐藏目标地址" : "显示目标地址"}
          </button>
          <button
            className="flex h-8 items-center gap-1.5 rounded-lg bg-primary px-3 text-xs font-medium text-primary-foreground transition-opacity hover:opacity-90 disabled:opacity-60"
            disabled={refreshing}
            type="button"
            onClick={() => void load(true)}
          >
            <RefreshCw className={refreshing ? "animate-spin" : ""} size={13} />
            刷新
          </button>
        </div>
      </div>

      <div className="flex min-h-0 flex-1 flex-col gap-3 lg:flex-row">
        {/* 画布 */}
        <div className="relative min-h-[420px] flex-1 overflow-hidden rounded-[14px] border border-[#1c2b40] bg-[#0a111c]">
          <div
            ref={viewportRef}
            className="absolute inset-0 touch-none select-none"
            style={{
              backgroundImage:
                "radial-gradient(rgba(148,163,184,0.16) 1.1px, transparent 1.1px)",
              backgroundSize: `${24 * view.k}px ${24 * view.k}px`,
              backgroundPosition: `${view.x}px ${view.y}px`,
              cursor: dragRef.current?.mode === "pan" ? "grabbing" : "default",
            }}
            onPointerCancel={onPointerUp}
            onPointerDown={onPointerDown}
            onPointerMove={onPointerMove}
            onPointerUp={onPointerUp}
          >
            <div
              className="absolute left-0 top-0"
              style={{
                transform: `translate(${view.x}px, ${view.y}px) scale(${view.k})`,
                transformOrigin: "0 0",
                willChange: "transform",
              }}
            >
              <svg
                className="pointer-events-none absolute left-0 top-0 overflow-visible"
                height="1"
                width="1"
              >
                <defs>
                  <style>{`@keyframes flvx-flow { to { stroke-dashoffset: -24; } }`}</style>
                  {Object.entries(EDGE_COLORS).map(([id, color]) => (
                    <marker
                      key={id}
                      id={`flvx-arrow-${id}`}
                      // 箭头大小固定，不随连线粗细（流量）放大
                      markerHeight="11"
                      markerUnits="userSpaceOnUse"
                      markerWidth="11"
                      orient="auto"
                      refX="7"
                      refY="4"
                      viewBox="0 0 8 8"
                    >
                      <path d="M0,0 L8,4 L0,8 z" fill={color} />
                    </marker>
                  ))}
                </defs>
                {baseLayout.divider ? (
                  <line
                    stroke="#2a3b52"
                    strokeDasharray="6 8"
                    strokeWidth="1.2"
                    x1={baseLayout.divider.x1}
                    x2={baseLayout.divider.x2}
                    y1={baseLayout.divider.y}
                    y2={baseLayout.divider.y}
                  />
                ) : null}
                {edgeList.map((edge) => {
                  const a = boxes.get(edge.from);
                  const b = boxes.get(edge.to);

                  if (!a || !b) return null;

                  return (
                    <EdgePath
                      key={edge.key}
                      a={a}
                      b={b}
                      edge={edge}
                      faded={Boolean(
                        highlight && !highlight.edgeKeys.has(edge.key),
                      )}
                      picked={
                        selection?.type === "edge" && selection.id === edge.key
                      }
                      width={edgeWidth(edge)}
                    />
                  );
                })}
              </svg>

              {baseLayout.divider ? (
                <div
                  className="pointer-events-none absolute -translate-y-1/2 whitespace-nowrap rounded-full border border-[#2a3b52] bg-[#0a111c] px-3 py-1 text-[11px] tracking-wide text-slate-400"
                  style={{
                    left: baseLayout.divider.x1 + 24,
                    top: baseLayout.divider.y,
                  }}
                >
                  未加入链路的待命节点 · {graph.standby.length}
                </div>
              ) : null}

              {edgeList.map((edge) => {
                const a = boxes.get(edge.from);
                const b = boxes.get(edge.to);

                if (!a || !b) return null;

                return (
                  <EdgeLabel
                    key={`label-${edge.key}`}
                    a={a}
                    b={b}
                    edge={edge}
                    faded={Boolean(
                      highlight && !highlight.edgeKeys.has(edge.key),
                    )}
                    picked={
                      selection?.type === "edge" && selection.id === edge.key
                    }
                  />
                );
              })}

              {nodeList.map((node) => {
                const box = boxes.get(node.key);

                return box ? (
                  <NodeCard
                    key={node.key}
                    box={box}
                    hideIp={!isAdmin}
                    node={node}
                    opacity={dim(node.key)}
                    selected={
                      selection?.type === "node" && selection.id === node.key
                    }
                  />
                ) : null;
              })}
              {graph.standby.map((node) => {
                const box = boxes.get(node.key);

                return box ? (
                  <NodeCard
                    key={node.key}
                    standby
                    box={box}
                    hideIp={!isAdmin}
                    node={node}
                    opacity={highlight ? dim(node.key) : 0.82}
                    selected={
                      selection?.type === "node" && selection.id === node.key
                    }
                  />
                ) : null;
              })}
            </div>
          </div>

          {/* 空 / 加载 / 错误 */}
          {loading ? (
            <Overlay>正在加载链路数据…</Overlay>
          ) : error && !forwards.length && !nodes.length ? (
            <Overlay>
              {error}
              <button
                className="mt-3 text-cyan-300 underline-offset-2 hover:underline"
                type="button"
                onClick={() => void load()}
              >
                重试
              </button>
            </Overlay>
          ) : graph.rules.length === 0 ? (
            <div className="pointer-events-none absolute inset-x-0 top-8 flex justify-center">
              <div className="pointer-events-auto rounded-xl border border-[#24384f] bg-[#0f1a29]/95 px-5 py-3 text-center text-xs text-slate-300 shadow-lg">
                {filterActive ? (
                  <>
                    当前筛选下没有转发规则。
                    <button
                      className="ml-2 text-cyan-300 hover:underline"
                      type="button"
                      onClick={() => {
                        setTunnelFilter("");
                        setUserFilter("");
                      }}
                    >
                      清除筛选
                    </button>
                  </>
                ) : (
                  <>
                    {isAdmin ? "还没有转发规则" : "你还没有转发规则"}
                    ，创建后链路会自动出现在画布中。
                    <button
                      className="ml-2 text-cyan-300 hover:underline"
                      type="button"
                      onClick={() => navigate("/forward")}
                    >
                      去创建 →
                    </button>
                  </>
                )}
              </div>
            </div>
          ) : null}

          {/* 缩放控制 */}
          <div className="absolute bottom-3 left-3 flex items-center gap-1 rounded-xl border border-[#24384f] bg-[#0f1a29]/95 p-1 shadow-lg">
            <CanvasButton label="缩小" onClick={() => zoomBy(1 / 1.2)}>
              <ZoomOut size={15} />
            </CanvasButton>
            <span className="w-11 text-center font-mono text-[11px] text-slate-400">
              {Math.round(view.k * 100)}%
            </span>
            <CanvasButton label="放大" onClick={() => zoomBy(1.2)}>
              <ZoomIn size={15} />
            </CanvasButton>
            <span className="mx-0.5 h-4 w-px bg-white/10" />
            <CanvasButton label="适应画布" onClick={fitView}>
              <Maximize2 size={14} />
            </CanvasButton>
            <CanvasButton label="重置布局" onClick={resetLayout}>
              <RotateCcw size={14} />
            </CanvasButton>
          </div>

          {/* 小地图 */}
          {!loading && boxes.size > 0 ? (
            <Minimap
              boxes={boxes}
              divider={baseLayout.divider}
              nodes={graph.nodes}
              view={view}
              viewSize={viewSize}
              onNavigate={centerOn}
            />
          ) : null}

          {/* 图例 */}
          <div className="pointer-events-none absolute bottom-3 right-[220px] hidden items-center gap-3 rounded-xl border border-[#24384f] bg-[#0f1a29]/95 px-3 py-2 text-[11px] text-slate-400 shadow-lg min-[1500px]:flex">
            <Legend dashed color={EDGE_COLORS.active} text="运行中" />
            <Legend dashed color={EDGE_COLORS.slow} text="延迟/丢包偏高" />
            <Legend dashed color={EDGE_COLORS.idle} text="已暂停" />
            <Legend dashed color={EDGE_COLORS.error} text="异常/离线" />
          </div>

          {/* 选中节点 / 目标 / 连线的详情与操作 */}
          {selectedNode?.members ? (
            <DetailCard
              title={selectedNode.name}
              onClose={() => setSelection(null)}
            >
              <div className="text-[11px] text-slate-400">
                {graph.nodes.get(selectedNode.groupFrom ?? "")?.name ??
                  "该节点"}{" "}
                后面还有 {selectedNode.members.length}{" "}
                个目标地址，已折叠以免画布过挤。
              </div>
              <div className="mt-2 max-h-[150px] space-y-0.5 overflow-y-auto font-mono text-[11px] text-slate-300">
                {selectedNode.members.slice(0, 60).map((m) => (
                  <div key={m} className="truncate">
                    {m}
                  </div>
                ))}
                {selectedNode.members.length > 60 ? (
                  <div className="text-slate-500">
                    … 共 {selectedNode.members.length} 个
                  </div>
                ) : null}
              </div>
              <TrafficRows
                rate={selectedNode.rate}
                traffic={selectedNode.traffic}
              />
              <div className="mt-3 flex gap-2">
                <ActionButton
                  icon={<Layers size={12} />}
                  onClick={() => toggleGroup(selectedNode.groupFrom ?? "")}
                >
                  在画布上展开
                </ActionButton>
              </div>
            </DetailCard>
          ) : selectedNode ? (
            <DetailCard
              title={
                selectedNode.kind === "target" ? "目标地址" : selectedNode.name
              }
              onClose={() => setSelection(null)}
            >
              <div className="space-y-1 font-mono text-[11px] text-slate-400">
                {selectedNode.kind === "target" ? (
                  <div className="text-slate-200">{selectedNode.name}</div>
                ) : !isAdmin ? (
                  <div className="font-sans">
                    节点 #{selectedNode.nodeId} · 由管理员维护
                  </div>
                ) : selectedNode.ips.length ? (
                  selectedNode.ips.map((ip) => <div key={ip}>{ip}</div>)
                ) : (
                  <div>未上报 IP</div>
                )}
                {selectedNode.version ? (
                  <div>版本 {selectedNode.version}</div>
                ) : null}
              </div>
              <TrafficRows
                rate={selectedNode.rate}
                traffic={selectedNode.traffic}
              />
              <div className="mt-2 text-[11px] text-slate-400">
                承载 {selectedNode.forwardIds.size} 条规则 ·{" "}
                {selectedNode.tunnelIds.size} 条隧道
              </div>
              {isAdmin &&
              selectedNode.kind === "node" &&
              selectedNode.nodeId ? (
                <div className="mt-3 flex gap-2">
                  <ActionButton
                    icon={<Pencil size={12} />}
                    onClick={() =>
                      navigate(focusLink("/node", selectedNode.nodeId!, "edit"))
                    }
                  >
                    编辑节点
                  </ActionButton>
                </div>
              ) : null}
            </DetailCard>
          ) : selectedEdge ? (
            <DetailCard
              title={`${graph.nodes.get(selectedEdge.from)?.name ?? "?"} → ${
                graph.nodes.get(selectedEdge.to)?.name ?? "?"
              }`}
              onClose={() => setSelection(null)}
            >
              <div className="flex flex-wrap gap-x-3 gap-y-1 text-[11px] text-slate-400">
                <span>
                  状态：
                  <span style={{ color: EDGE_COLORS[edgeState(selectedEdge)] }}>
                    {
                      {
                        active: "运行中",
                        slow: "延迟/丢包偏高",
                        idle: "已暂停",
                        error: selectedEdge.error ?? "异常",
                      }[edgeState(selectedEdge)]
                    }
                  </span>
                </span>
                {selectedEdge.latency !== undefined ? (
                  <span>延迟 {Math.round(selectedEdge.latency)} ms</span>
                ) : null}
                {selectedEdge.loss !== undefined ? (
                  <span>丢包 {Number(selectedEdge.loss.toFixed(1))}%</span>
                ) : null}
              </div>
              <TrafficRows
                rate={selectedEdge.rate}
                traffic={selectedEdge.traffic}
              />
              <div className="mt-2 text-[11px] text-slate-400">
                {selectedEdge.forwardIds.size} 条规则经过 · 所属隧道：
              </div>
              <div className="mt-1.5 max-h-[180px] space-y-1.5 overflow-y-auto">
                {[...selectedEdge.tunnelIds].map((tid) => {
                  const tunnel = tunnelById.get(tid);

                  return (
                    <div
                      key={tid}
                      className="flex items-center gap-2 rounded-lg bg-white/[0.04] px-2 py-1.5"
                    >
                      <span className="min-w-0 flex-1 truncate text-[12px] text-slate-200">
                        {tunnel?.name ?? `隧道 #${tid}`}
                        <span className="ml-1 text-[10.5px] text-slate-500">
                          {Number(tunnel?.type) === 2 ? "隧道转发" : "端口转发"}
                        </span>
                      </span>
                      {isAdmin ? (
                        <>
                          <IconAction
                            label="诊断隧道"
                            onClick={() =>
                              navigate(focusLink("/tunnel", tid, "diagnose"))
                            }
                          >
                            <Stethoscope size={13} />
                          </IconAction>
                          <IconAction
                            label="编辑隧道"
                            onClick={() =>
                              navigate(focusLink("/tunnel", tid, "edit"))
                            }
                          >
                            <Pencil size={13} />
                          </IconAction>
                        </>
                      ) : null}
                    </div>
                  );
                })}
              </div>
            </DetailCard>
          ) : null}

          {!panelOpen ? (
            <button
              className="absolute right-3 top-3 hidden rounded-lg border border-[#24384f] bg-[#0f1a29]/95 px-3 py-1.5 text-xs text-slate-300 shadow-lg hover:text-white lg:block"
              type="button"
              onClick={() => setPanelOpen(true)}
            >
              转发规则 ({graph.rules.length})
            </button>
          ) : null}
        </div>

        {/* 规则面板 */}
        {panelOpen ? (
          <aside className="flex max-h-[46vh] min-h-0 w-full shrink-0 flex-col rounded-[14px] border border-divider bg-content1 lg:max-h-none lg:w-[320px]">
            <div className="flex items-center justify-between border-b border-divider px-4 py-3">
              <div>
                <div className="text-sm font-semibold text-foreground">
                  {isAdmin ? "转发规则" : "我的转发规则"}
                </div>
                <div className="text-[11px] text-default-500">
                  点击规则高亮链路，并可暂停、诊断、编辑
                </div>
              </div>
              <button
                className="hidden rounded-md p-1 text-default-400 hover:bg-content2 hover:text-default-700 lg:block"
                title="收起"
                type="button"
                onClick={() => setPanelOpen(false)}
              >
                <X size={15} />
              </button>
            </div>
            <div className="px-3 pt-3">
              <label className="flex h-8 items-center gap-2 rounded-lg border border-input bg-content2 px-2.5 text-xs text-default-500 focus-within:border-primary">
                <Search size={13} />
                <input
                  className="h-full min-w-0 flex-1 bg-transparent text-foreground outline-none placeholder:text-default-400"
                  placeholder="搜索名称 / 端口 / 目标"
                  value={search}
                  onChange={(e) => setSearch(e.target.value)}
                />
              </label>
            </div>
            <div className="min-h-0 flex-1 space-y-1.5 overflow-y-auto p-3">
              {filteredRules.length === 0 ? (
                <div className="py-8 text-center text-xs text-default-400">
                  {graph.rules.length ? "没有匹配的规则" : "暂无转发规则"}
                </div>
              ) : (
                filteredRules.map((rule) => {
                  const id = String(rule.forward.id);
                  const active =
                    selection?.type === "rule" && selection.id === id;
                  const running = Number(rule.forward.status) === 1;
                  const forwardId = Number(rule.forward.id);
                  const rate = rates.get(forwardId);
                  const busy = busyRuleId === forwardId;
                  const toggleSelect = () =>
                    setSelection(active ? null : { type: "rule", id });

                  return (
                    <div
                      key={id}
                      className={`w-full cursor-pointer rounded-lg border px-3 py-2.5 text-left transition-colors ${
                        active
                          ? "border-primary/50 bg-primary/[0.07]"
                          : "border-transparent hover:border-divider hover:bg-content2"
                      }`}
                      role="button"
                      tabIndex={0}
                      onClick={toggleSelect}
                      onKeyDown={(e) => {
                        if (e.target !== e.currentTarget) return;
                        if (e.key === "Enter" || e.key === " ") {
                          e.preventDefault();
                          toggleSelect();
                        }
                      }}
                    >
                      <div className="flex items-center gap-2">
                        <span
                          className={`h-1.5 w-1.5 shrink-0 rounded-full ${
                            running ? "bg-success" : "bg-default-400"
                          }`}
                        />
                        <span className="truncate text-[13px] font-medium text-foreground">
                          {rule.forward.name}
                        </span>
                        <span className="ml-auto shrink-0 font-mono text-[11px] text-default-500">
                          :{rule.forward.inPort ?? "-"}
                        </span>
                      </div>
                      <div className="mt-1 truncate pl-3.5 text-[11px] text-default-500">
                        {rule.forward.tunnelName || rule.tunnel?.name || "—"}
                        {isAdmin && rule.forward.userName
                          ? ` · ${rule.forward.userName}`
                          : ""}
                        {running ? "" : " · 已暂停"}
                      </div>
                      <div className="mt-1 line-clamp-2 break-all pl-3.5 font-mono text-[11px] leading-4 text-default-600">
                        {rulePathText(rule, graph)}
                      </div>
                      <div className="mt-1 flex gap-3 pl-3.5 font-mono text-[10.5px] text-default-500">
                        <span>
                          ↑{formatTraffic(Number(rule.forward.inFlow || 0))}
                        </span>
                        <span>
                          ↓{formatTraffic(Number(rule.forward.outFlow || 0))}
                        </span>
                        {rate !== undefined ? (
                          <span className="text-primary">
                            {formatRate(rate)}
                          </span>
                        ) : null}
                      </div>
                      {active ? (
                        <div className="mt-2.5 flex flex-wrap gap-1.5 pl-3.5">
                          <RuleAction
                            disabled={busy}
                            icon={
                              running ? <Pause size={12} /> : <Play size={12} />
                            }
                            onClick={() => void toggleRule(rule.forward)}
                          >
                            {busy ? "处理中…" : running ? "暂停" : "恢复"}
                          </RuleAction>
                          <RuleAction
                            icon={<Stethoscope size={12} />}
                            onClick={() =>
                              navigate(
                                focusLink("/forward", forwardId, "diagnose"),
                              )
                            }
                          >
                            诊断
                          </RuleAction>
                          <RuleAction
                            icon={<Pencil size={12} />}
                            onClick={() =>
                              navigate(focusLink("/forward", forwardId, "edit"))
                            }
                          >
                            编辑
                          </RuleAction>
                        </div>
                      ) : null}
                    </div>
                  );
                })
              )}
            </div>
          </aside>
        ) : null}
      </div>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* 画布元素（memo：拖动时只有位置变化的卡片和相连的连线重绘）            */
/* ------------------------------------------------------------------ */

const NodeCard = memo(function NodeCard({
  node,
  box,
  selected,
  opacity,
  standby = false,
  hideIp,
}: {
  node: GraphNode;
  box: Box;
  selected: boolean;
  opacity: number;
  standby?: boolean;
  hideIp: boolean;
}) {
  if (node.members) {
    return (
      <div
        className={`absolute flex cursor-pointer items-center gap-2.5 rounded-xl border border-dashed bg-[#0e1826]/95 px-3.5 shadow-[0_8px_24px_rgba(0,0,0,0.35)] transition-[opacity,box-shadow] ${
          selected
            ? "border-sky-300 ring-2 ring-sky-400/40"
            : "border-[#3a5577] hover:border-sky-400/60"
        }`}
        data-node-key={node.key}
        style={{
          left: box.x,
          top: box.y,
          width: box.w,
          height: box.h,
          opacity,
        }}
        title={`${node.members.slice(0, 12).join("\n")}${
          node.members.length > 12 ? "\n…" : ""
        }\n点击查看并展开`}
      >
        <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-sky-400/15 text-sky-300">
          <Layers size={14} />
        </div>
        <div className="min-w-0">
          <div className="text-[10.5px] text-slate-500">已折叠</div>
          <div className="truncate text-[12.5px] font-semibold text-slate-100">
            {node.name}
          </div>
        </div>
      </div>
    );
  }

  if (node.kind === "target") {
    return (
      <div
        className={`absolute flex cursor-grab items-center gap-2.5 rounded-xl border border-dashed bg-[#0e1826]/95 px-3.5 shadow-[0_8px_24px_rgba(0,0,0,0.35)] transition-[opacity,box-shadow] active:cursor-grabbing ${
          selected
            ? "border-sky-300 ring-2 ring-sky-400/40"
            : "border-[#2f4560]"
        }`}
        data-node-key={node.key}
        style={{
          left: box.x,
          top: box.y,
          width: box.w,
          height: box.h,
          opacity,
        }}
        title={node.name}
      >
        <div className="flex h-7 w-7 shrink-0 items-center justify-center rounded-lg bg-sky-400/10 text-sky-300">
          <Globe size={14} />
        </div>
        <div className="min-w-0">
          <div className="text-[10.5px] text-slate-500">目标地址</div>
          <div className="truncate font-mono text-[12px] text-slate-200">
            {node.name}
          </div>
        </div>
      </div>
    );
  }

  const accent = standby
    ? "bg-slate-500"
    : node.online
      ? "bg-cyan-400 shadow-[0_0_12px_rgba(34,211,238,0.8)]"
      : "bg-rose-500 shadow-[0_0_12px_rgba(244,63,94,0.7)]";

  return (
    <div
      className={`absolute cursor-grab overflow-hidden rounded-[13px] border bg-[#111c2c]/95 shadow-[0_10px_30px_rgba(0,0,0,0.4)] transition-[opacity,box-shadow,border-color] active:cursor-grabbing ${
        selected
          ? "border-cyan-300/80 ring-2 ring-cyan-400/30"
          : standby
            ? "border-[#23344a] hover:border-[#35506f]"
            : "border-[#24384f] hover:border-cyan-400/50"
      }`}
      data-node-key={node.key}
      style={{ left: box.x, top: box.y, width: box.w, height: box.h, opacity }}
    >
      <span
        className={`absolute bottom-3 left-0 top-3 w-[3px] rounded-r-full ${accent}`}
      />
      <div className="flex items-center gap-2.5 px-4 pt-3">
        <div
          className={`flex h-8 w-8 shrink-0 items-center justify-center rounded-lg ${
            standby
              ? "bg-slate-500/15 text-slate-400"
              : "bg-cyan-400/10 text-cyan-300"
          }`}
        >
          <Server size={16} />
        </div>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13.5px] font-semibold text-white">
            {node.name}
          </div>
          <div className="font-mono text-[11px] text-slate-500">
            #{node.nodeId}
          </div>
        </div>
        <span
          className={`flex items-center gap-1 text-[10.5px] ${
            node.online ? "text-emerald-300" : "text-rose-300"
          }`}
        >
          <span
            className={`h-1.5 w-1.5 rounded-full ${node.online ? "bg-emerald-400" : "bg-rose-400"}`}
          />
          {node.online ? "在线" : "离线"}
        </span>
      </div>
      <div className="mx-4 my-2 border-t border-white/[0.06]" />
      <div className="space-y-0.5 px-4 font-mono text-[11px] leading-4 text-slate-400">
        {hideIp ? (
          <div className="truncate font-sans text-slate-500">
            {node.tunnelIds.size} 条隧道经过
          </div>
        ) : (
          <>
            <div className="truncate">{node.ips[0] ?? "未上报 IP"}</div>
            {node.ips[1] ? (
              <div className="truncate text-slate-500">{node.ips[1]}</div>
            ) : null}
          </>
        )}
      </div>
      <div className="absolute bottom-2.5 left-4 right-4 flex items-center gap-1.5 overflow-hidden">
        {[...node.roles].map((role) => (
          <span
            key={role}
            className="rounded-md bg-cyan-400/10 px-1.5 py-px text-[10px] text-cyan-200"
          >
            {ROLE_TEXT[role]}
          </span>
        ))}
        {standby ? (
          <span className="rounded-md bg-slate-500/15 px-1.5 py-px text-[10px] text-slate-400">
            待命
          </span>
        ) : null}
        {node.forwardIds.size ? (
          <span className="ml-auto truncate text-[10.5px] text-slate-500">
            {node.forwardIds.size} 条规则
            {node.rate ? (
              <span className="ml-1 font-mono text-cyan-300/80">
                · {formatRate(node.rate)}
              </span>
            ) : null}
          </span>
        ) : node.version ? (
          <span className="ml-auto truncate font-mono text-[10.5px] text-slate-600">
            {node.version.startsWith("v") ? "" : "v"}
            {node.version}
          </span>
        ) : null}
      </div>
    </div>
  );
});

const EdgePath = memo(function EdgePath({
  edge,
  a,
  b,
  faded,
  picked,
  width,
}: {
  edge: GraphEdge;
  a: Box;
  b: Box;
  faded: boolean;
  picked: boolean;
  width: number;
}) {
  const { d } = edgeGeometry(a, b);
  const state = edgeState(edge);
  const color = EDGE_COLORS[state];
  const flowing = state === "active" || state === "slow";

  return (
    <g opacity={faded ? 0.12 : 1}>
      {flowing || picked ? (
        <path
          d={d}
          fill="none"
          stroke={color}
          strokeOpacity={picked ? 0.3 : 0.12}
          strokeWidth={width + (picked ? 8 : 5)}
        />
      ) : null}
      <path
        d={d}
        fill="none"
        markerEnd={`url(#flvx-arrow-${state})`}
        stroke={color}
        strokeDasharray={state === "idle" ? "3 7" : "7 5"}
        strokeLinecap="round"
        strokeWidth={width}
        style={
          flowing
            ? {
                // 偏慢的链路流动得更慢，直观提示
                animation: `flvx-flow ${state === "slow" ? 2.4 : 1.2}s linear infinite`,
              }
            : undefined
        }
      />
      {/* 透明的粗描边，方便点中细线 */}
      <path
        className="cursor-pointer"
        d={d}
        data-edge-key={edge.key}
        fill="none"
        pointerEvents="stroke"
        stroke="transparent"
        strokeWidth={16}
      />
    </g>
  );
});

const EDGE_LABEL_TONE = {
  error: "border-rose-400/50 text-rose-200",
  slow: "border-amber-400/50 text-amber-200",
  active: "border-cyan-400/45 text-cyan-100",
  idle: "border-slate-500/40 text-slate-400",
} as const;

const EdgeLabel = memo(function EdgeLabel({
  edge,
  a,
  b,
  faded,
  picked,
}: {
  edge: GraphEdge;
  a: Box;
  b: Box;
  faded: boolean;
  picked: boolean;
}) {
  const { mx, my } = edgeGeometry(a, b);
  const rate = edge.rate ? ` · ${formatRate(edge.rate)}` : "";

  return (
    <div
      className={`absolute -translate-x-1/2 -translate-y-1/2 cursor-pointer whitespace-nowrap rounded-full border bg-[#0b1422] px-2.5 py-[3px] font-mono text-[10.5px] shadow-[0_4px_14px_rgba(0,0,0,0.45)] ${
        EDGE_LABEL_TONE[edgeState(edge)]
      } ${picked ? "ring-2 ring-white/25" : ""}`}
      data-edge-key={edge.key}
      style={{ left: mx, top: my, opacity: faded ? 0.15 : 1 }}
      title={`${edgeTitle(edge)}\n累计流量 ${formatTraffic(edge.traffic)}${
        edge.rate !== undefined ? `\n实时速率 ${formatRate(edge.rate)}` : ""
      }\n点击查看详情与操作`}
    >
      {edgeLabel(edge)}
      {rate}
    </div>
  );
});

/* ------------------------------------------------------------------ */
/* 小地图                                                              */
/* ------------------------------------------------------------------ */

const MINIMAP_W = 200;
const MINIMAP_H = 128;

function Minimap({
  boxes,
  divider,
  nodes,
  view,
  viewSize,
  onNavigate,
}: {
  boxes: Map<string, Box>;
  divider: TopologyLayout["divider"];
  nodes: Map<string, GraphNode>;
  view: View;
  viewSize: { w: number; h: number };
  onNavigate: (wx: number, wy: number) => void;
}) {
  const draggingRef = useRef(false);
  const b = boundsOf(boxes.values(), divider);
  const pad = 40;
  const minX = b.minX - pad;
  const minY = b.minY - pad;
  const bw = b.maxX - b.minX + pad * 2;
  const bh = b.maxY - b.minY + pad * 2;
  const s = Math.min(MINIMAP_W / bw, MINIMAP_H / bh);
  const ox = (MINIMAP_W - bw * s) / 2;
  const oy = (MINIMAP_H - bh * s) / 2;
  const toMap = (x: number, y: number) => ({
    x: ox + (x - minX) * s,
    y: oy + (y - minY) * s,
  });
  const vp = toMap(-view.x / view.k, -view.y / view.k);
  const vw = (viewSize.w / view.k) * s;
  const vh = (viewSize.h / view.k) * s;

  const navigateFrom = (event: React.PointerEvent<SVGSVGElement>) => {
    const rect = event.currentTarget.getBoundingClientRect();
    const px = ((event.clientX - rect.left) / rect.width) * MINIMAP_W;
    const py = ((event.clientY - rect.top) / rect.height) * MINIMAP_H;

    onNavigate(minX + (px - ox) / s, minY + (py - oy) / s);
  };

  return (
    <div className="absolute bottom-3 right-3 hidden rounded-xl border border-[#24384f] bg-[#0f1a29]/95 p-1.5 shadow-lg sm:block">
      <svg
        aria-label="小地图：点击或拖动以移动视图"
        className="block cursor-pointer touch-none"
        height={MINIMAP_H}
        role="img"
        width={MINIMAP_W}
        onPointerDown={(e) => {
          draggingRef.current = true;
          capturePointer(e.currentTarget, e.pointerId);
          navigateFrom(e);
        }}
        onPointerMove={(e) => {
          if (draggingRef.current) navigateFrom(e);
        }}
        onPointerUp={(e) => {
          draggingRef.current = false;
          if (e.currentTarget.hasPointerCapture(e.pointerId)) {
            e.currentTarget.releasePointerCapture(e.pointerId);
          }
        }}
      >
        {[...boxes.entries()].map(([key, box]) => {
          const p = toMap(box.x, box.y);
          const node = nodes.get(key);
          const fill = !node
            ? "#3b4a5e"
            : node.kind === "target"
              ? "#38bdf8"
              : node.online
                ? "#22d3ee"
                : "#f87171";

          return (
            <rect
              key={key}
              fill={fill}
              fillOpacity={node?.kind === "target" ? 0.45 : 0.75}
              height={Math.max(2, box.h * s)}
              rx={1.5}
              width={Math.max(2, box.w * s)}
              x={p.x}
              y={p.y}
            />
          );
        })}
        {viewSize.w > 0 ? (
          <rect
            fill="rgba(255,255,255,0.05)"
            height={vh}
            stroke="rgba(255,255,255,0.7)"
            strokeWidth={1}
            width={vw}
            x={vp.x}
            y={vp.y}
          />
        ) : null}
      </svg>
    </div>
  );
}

/* ------------------------------------------------------------------ */
/* 小组件                                                              */
/* ------------------------------------------------------------------ */

function FilterSelect({
  label,
  allLabel,
  value,
  options,
  onChange,
}: {
  label: string;
  allLabel: string;
  value: string;
  options: { value: string; label: string }[];
  onChange: (value: string) => void;
}) {
  return (
    <select
      aria-label={label}
      className={`h-8 max-w-[160px] rounded-lg border px-2 text-xs outline-none transition-colors focus:border-primary ${
        value
          ? "border-primary/40 bg-primary/10 text-primary"
          : "border-divider bg-content1 text-default-600"
      }`}
      title={label}
      value={value}
      onChange={(e) => onChange(e.target.value)}
    >
      <option value="">{allLabel}</option>
      {options.map((o) => (
        <option key={o.value} value={o.value}>
          {o.label}
        </option>
      ))}
    </select>
  );
}

function DetailCard({
  title,
  onClose,
  children,
}: {
  title: string;
  onClose: () => void;
  children: React.ReactNode;
}) {
  return (
    <div className="absolute left-3 top-3 w-[280px] rounded-xl border border-[#24384f] bg-[#0f1a29]/95 p-3 text-xs text-slate-300 shadow-xl">
      <div className="mb-2 flex items-center justify-between gap-2">
        <span className="truncate font-semibold text-white">{title}</span>
        <button
          aria-label="关闭"
          className="shrink-0 text-slate-500 hover:text-slate-200"
          type="button"
          onClick={onClose}
        >
          <X size={14} />
        </button>
      </div>
      {children}
    </div>
  );
}

function TrafficRows({ traffic, rate }: { traffic: number; rate?: number }) {
  return (
    <div className="mt-2 grid grid-cols-2 gap-2 border-t border-white/[0.06] pt-2">
      <div>
        <div className="text-[10.5px] text-slate-500">累计流量</div>
        <div className="font-mono text-[12.5px] text-slate-100">
          {formatTraffic(traffic)}
        </div>
      </div>
      <div>
        <div className="text-[10.5px] text-slate-500">实时速率</div>
        <div className="font-mono text-[12.5px] text-cyan-200">
          {rate !== undefined ? formatRate(rate) : "采样中"}
        </div>
      </div>
    </div>
  );
}

function ActionButton({
  children,
  icon,
  onClick,
}: {
  children: React.ReactNode;
  icon: React.ReactNode;
  onClick: () => void;
}) {
  return (
    <button
      className="flex h-7 items-center gap-1.5 rounded-lg border border-cyan-400/30 bg-cyan-400/10 px-2.5 text-[11.5px] text-cyan-100 transition-colors hover:bg-cyan-400/20"
      type="button"
      onClick={onClick}
    >
      {icon}
      {children}
    </button>
  );
}

function IconAction({
  children,
  label,
  onClick,
}: {
  children: React.ReactNode;
  label: string;
  onClick: () => void;
}) {
  return (
    <button
      aria-label={label}
      className="flex h-6 w-6 shrink-0 items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-white/10 hover:text-white"
      title={label}
      type="button"
      onClick={onClick}
    >
      {children}
    </button>
  );
}

function RuleAction({
  children,
  icon,
  disabled,
  onClick,
}: {
  children: React.ReactNode;
  icon: React.ReactNode;
  disabled?: boolean;
  onClick: () => void;
}) {
  return (
    <button
      className="flex h-7 items-center gap-1 rounded-md border border-divider bg-content1 px-2 text-[11.5px] text-default-700 transition-colors hover:border-primary/40 hover:text-primary disabled:opacity-60"
      disabled={disabled}
      type="button"
      onClick={(e) => {
        e.stopPropagation();
        onClick();
      }}
    >
      {icon}
      {children}
    </button>
  );
}

function StatChip({ label, value }: { label: string; value: string }) {
  return (
    <span className="flex h-8 items-center gap-1.5 rounded-lg border border-divider bg-content1 px-2.5">
      <span className="text-default-500">{label}</span>
      <span className="font-mono font-semibold text-foreground">{value}</span>
    </span>
  );
}

function CanvasButton({
  children,
  label,
  onClick,
}: {
  children: React.ReactNode;
  label: string;
  onClick: () => void;
}) {
  return (
    <button
      aria-label={label}
      className="flex h-7 w-7 items-center justify-center rounded-lg text-slate-400 transition-colors hover:bg-white/[0.07] hover:text-white"
      title={label}
      type="button"
      onClick={onClick}
    >
      {children}
    </button>
  );
}

function Legend({
  color,
  text,
  dashed,
}: {
  color: string;
  text: string;
  dashed?: boolean;
}) {
  return (
    <span className="flex items-center gap-1.5">
      <svg height="6" width="22">
        <line
          stroke={color}
          strokeDasharray={dashed ? "5 3" : undefined}
          strokeWidth="2"
          x1="0"
          x2="22"
          y1="3"
          y2="3"
        />
      </svg>
      {text}
    </span>
  );
}

function Overlay({ children }: { children: React.ReactNode }) {
  return (
    <div className="absolute inset-0 flex flex-col items-center justify-center bg-[#0a111c]/70 text-sm text-slate-300">
      {children}
    </div>
  );
}
